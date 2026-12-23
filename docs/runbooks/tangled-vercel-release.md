# Tangled Production releases

Canonical repository: https://tangled.org/samclemente.me/my-context-protocol.
Workflow: .tangled/workflows/release.yml.

The workflow accepts pushes to main and manual runs. Its first step rejects
forks, non-main refs, and a candidate that differs from canonical main.
It runs the existing scripts/ci.sh checks before deploying a staged Production
build to project prj_jC1eRUJ0CHZvHp7Eej3AUAS4yUq7 in team
team_bkhdFggoSZpUiLHe0aLuShOR. Only a ready build is promoted.

## One-time setup

1. Select the hosted spindle spindle.tangled.network in repository pipeline settings.
2. Configure VERCEL_TOKEN as a repository pipeline secret using an owner-managed
   Vercel token scoped to the deployment team. Never put its value in source,
   chat, command arguments or logs. Do not copy a local login credential.
3. Merge the reviewed release candidate into canonical main and follow the
   resulting Tangled pipeline. A manual run must specify refs/heads/main.
4. Confirm the pipeline passed, Vercel reports the intended revision, and the
   actual tenant OAuth consent flow renders and submits correctly in Chrome.

Tangled exposes repository secrets to trusted same-repository workflows, so
repository push access must be treated as credential access. The Vercel token
is removed from the test process environment. Review repository and dependency
changes before releasing.

This workflow does not yet provide branch Preview deployments. Production
credentials and data must never be used for ordinary branch previews.

## Current rollout status

The OAuth styling commit is c4467a4. Hosted spindle enablement requires owner
approval; the credential must be configured by the owner in Tangled settings.
The initial manual staged build dpl_6BGHpfKnnsNgEMwNmvYr1VDve8Di was cancelled
without assigning Production aliases. No styling release is claimed.

References:
- https://tangled.org/docs/spindles/workflows/
- https://tangled.org/docs/spindles/secrets/
