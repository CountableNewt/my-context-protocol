"use client";

import Link from "next/link";
import { PencilIcon } from "lucide-react";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuTrigger,
} from "@/components/ui/context-menu";
import { glassSurfaceClasses } from "@/lib/glass";
import { cn } from "@/lib/utils";
import { ProjectConnectionSummary } from "./project-connection-summary";
import type { Project } from "@/lib/types";

interface ProjectCardProps {
  project: Project;
  onRequestRename?: () => void;
}

export function ProjectCard({ project, onRequestRename }: ProjectCardProps) {
  return (
    <ContextMenu>
      <ContextMenuTrigger
        title="Right-Click for Actions"
        render={<div className="group/project-card relative h-full min-h-0" />}
      >
        <Card
          className={cn(
            "@container/project-card relative h-full rounded-xl ring-0 transition-colors hover:bg-muted/40",
            glassSurfaceClasses("subtle")
          )}
        >
          <CardHeader className="flex shrink-0 flex-row items-start justify-between gap-2 pb-1">
            <div className="min-w-0 flex-1 space-y-1.5">
              <h3 className="min-w-0 truncate font-semibold">
                <Link
                  href={`/projects/${project.id}`}
                  className="outline-none after:absolute after:inset-0 after:rounded-xl focus-visible:after:ring-2 focus-visible:after:ring-ring focus-visible:after:ring-offset-2 focus-visible:after:ring-offset-background"
                >
                  {project.name}
                </Link>
              </h3>
              <div className="flex flex-wrap items-center gap-1.5">
                <Badge variant="secondary">{project.slug}</Badge>
                {project.mcp_oauth_enabled ? (
                  <Badge variant="outline" className="text-xs font-normal">
                    MCP OAuth
                  </Badge>
                ) : null}
              </div>
            </div>
            {onRequestRename ? (
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={`Edit name for ${project.name}`}
                title="Edit name"
                className="relative z-10 -mr-1.5 -mt-1 shrink-0 text-muted-foreground opacity-70 transition-opacity hover:text-foreground hover:opacity-100 group-hover/project-card:opacity-100 focus-visible:opacity-100"
                onClick={(e) => {
                  e.preventDefault();
                  e.stopPropagation();
                  onRequestRename();
                }}
              >
                <PencilIcon className="size-3.5" aria-hidden="true" />
              </Button>
            ) : null}
          </CardHeader>
          <CardContent className="flex flex-1 flex-col gap-3">
            <ProjectConnectionSummary project={project} />
            <p
              className="text-muted-foreground mt-auto truncate font-mono text-xs"
              title={project.mcp_url ?? undefined}
            >
              {project.mcp_url ?? "MCP URL not configured on server"}
            </p>
          </CardContent>
        </Card>
      </ContextMenuTrigger>
      <ContextMenuContent>
        <ContextMenuItem
          onClick={() => {
            onRequestRename?.();
          }}
        >
          Edit Name
        </ContextMenuItem>
      </ContextMenuContent>
    </ContextMenu>
  );
}
