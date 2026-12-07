#!/usr/bin/env python3
"""Check local draft contract consistency; not a substitute for ATProto validation."""
import argparse
import json
from pathlib import Path
import re
import sys

NSID = re.compile(r'^dev\.mycontextprotocol\.(?:[a-z][a-z0-9]*\.)+[a-zA-Z][a-zA-Z0-9]*$')
TYPES = {'boolean', 'integer', 'string', 'bytes', 'cid-link', 'blob', 'array', 'object', 'params', 'token', 'ref', 'union', 'unknown', 'record', 'query', 'procedure', 'subscription', 'permission-set', 'space'}


def check(root, require_complete=False):
    directory = root / 'lexicons'
    manifest = json.loads((directory / 'operations.json').read_text())
    schemas = {}
    for path in sorted(directory.glob('*.json')):
        if path.name == 'operations.json':
            continue
        value = json.loads(path.read_text())
        assert value.get('lexicon') == 1, f'{path}: unsupported Lexicon version'
        nsid = value.get('id', '')
        assert NSID.fullmatch(nsid), f'{path}: invalid product NSID'
        assert path.stem == nsid, f'{path}: filename must equal NSID'
        assert isinstance(value.get('defs'), dict) and value['defs'], f'{path}: definitions required'
        assert nsid not in schemas, f'{path}: duplicate NSID'
        schemas[nsid] = value

    def walk(node, owner):
        if not isinstance(node, dict):
            return
        kind = node.get('type')
        assert kind in TYPES, f'{owner}: invalid definition type {kind}'
        if kind in ('object', 'params'):
            assert isinstance(node.get('properties'), dict), f'{owner}: properties required'
            assert set(node.get('required', [])) <= node['properties'].keys(), f'{owner}: unknown required property'
            for child in node['properties'].values():
                walk(child, owner)
        elif kind == 'array':
            walk(node['items'], owner)
        elif kind == 'ref':
            target, _, fragment = node['ref'].partition('#')
            target = target or owner
            assert target in schemas and (fragment or 'main') in schemas[target]['defs'], f'{owner}: unresolved reference {node["ref"]}'
        elif kind in ('query', 'procedure'):
            assert kind != 'query' or 'input' not in node, f'{owner}: query has input body'
            if 'parameters' in node:
                assert node['parameters'].get('type') == 'params'
                walk(node['parameters'], owner)
            for direction in ('input', 'output'):
                if direction in node:
                    assert node[direction].get('encoding') == 'application/json'
                    walk(node[direction]['schema'], owner)
        elif kind == 'space':
            assert node is schemas[owner]['defs'].get('main'), f'{owner}: space must be the main definition'
            assert node.get('key') == 'any', f'{owner}: project Spaces require distinct project keys'
            assert isinstance(node.get('title'), str) and 0 < len(node['title']) <= 64, f'{owner}: space title required'
            collections = node.get('collections')
            assert isinstance(collections, list) and collections and len(collections) == len(set(collections)), f'{owner}: unique space collections required'
            for collection in collections:
                assert collection in schemas and schemas[collection]['defs'].get('main', {}).get('type') == 'record', f'{owner}: unresolved space collection {collection}'
        elif kind == 'permission-set':
            permissions = node.get('permissions')
            assert isinstance(permissions, list), f'{owner}: permissions array required'
            for permission in permissions:
                assert permission.get('type') == 'permission', f'{owner}: invalid permission entry'
                resource = permission.get('resource')
                if resource == 'repo':
                    assert not any(collection.startswith('dev.mycontextprotocol.data.') for collection in permission.get('collection', [])), f'{owner}: public project record grants are retired'
                elif resource == 'space':
                    target = permission.get('spaceType')
                    assert target in schemas and schemas[target]['defs'].get('main', {}).get('type') == 'space', f'{owner}: unresolved space type'
                    assert target.startswith(owner.rsplit('.', 1)[0] + '.'), f'{owner}: space permission exceeds its namespace'
                    assert permission.get('authority') == 'self', f'{owner}: project space permission must be owner-only'
                    assert set(permission.get('action', [])) == {'read_self', 'create', 'delete'}, f'{owner}: project space permission must use immutable owner records'
                    assert permission.get('manage') == ['create'], f'{owner}: project space policy changes are not granted'
                    assert set(permission.get('collection', [])) == set(schemas[target]['defs']['main']['collections']), f'{owner}: space permission collections differ from declaration'

    # Validate Space declarations before the permission sets derived from them,
    # so a broken declaration reports its own error on every filesystem.
    for nsid, value in sorted(schemas.items(), key=lambda item: (item[1]['defs'].get('main', {}).get('type') != 'space', item[0])):
        for definition in value['defs'].values():
            walk(definition, nsid)
    routes, names = set(), set()
    pending = 0
    for item in manifest['operations']:
        route = (item['service'], item['method'], item['path'])
        assert route not in routes, f'duplicate route: {route}'
        routes.add(route)
        assert NSID.fullmatch(item['nsid']), f'invalid operation NSID: {item["nsid"]}'
        assert item['nsid'] not in names, f'duplicate operation NSID: {item["nsid"]}'
        names.add(item['nsid'])
        assert (root / item['source']).is_file(), f'missing owning source: {item["source"]}'
        assert item['authorization'] in ('account', 'admin', 'internal', 'tenant')
        if item['contract'] == 'draft':
            assert item['nsid'] in schemas, f'missing draft schema: {item["nsid"]}'
            expected = 'query' if item['method'] == 'GET' else 'procedure'
            assert schemas[item['nsid']]['defs']['main']['type'] == expected
        else:
            assert item['contract'] == 'pending'
            pending += 1
        assert item['runtime'] in ('pending', 'implemented')
        assert item['publication'] in ('pending', 'published')
        if require_complete:
            assert item['contract'] == 'draft' and item['runtime'] == 'implemented' and item['publication'] == 'published', f'incomplete operation: {item["nsid"]}'
    for item in manifest['exceptions']:
        assert item['reason'] and (root / item['source']).is_file()
    frontend = sorted(str(p.relative_to(root)) for p in (root / 'apps/web/app/api').rglob('route.ts'))
    assert frontend == manifest['frontend']['sources'], 'frontend API route inventory drift'
    assert manifest['namespace'] == 'dev.mycontextprotocol'
    return len(schemas), len(routes), pending


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--require-complete', action='store_true', help='Fail until every operation is implemented and published (release gate).')
    args = parser.parse_args()
    try:
        schemas, routes, pending = check(Path(__file__).resolve().parents[1], args.require_complete)
    except (AssertionError, KeyError, ValueError) as error:
        print(f'Lexicon check failed: {error}', file=sys.stderr)
        return 1
    print(f'Checked {schemas} draft schemas and {routes} operation mappings; {pending} contracts remain pending.')
    return 0


if __name__ == '__main__':
    sys.exit(main())
