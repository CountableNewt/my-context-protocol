"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { fetchProjects } from "@/lib/projects-api";
import { ProjectCard } from "@/components/dashboard/project-card";
import { CreateProjectDialog } from "@/components/dashboard/create-project-dialog";
import { RenameProjectDialog } from "@/components/dashboard/rename-project-dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { glassSurfaceClasses } from "@/lib/glass";
import { cn } from "@/lib/utils";
import type { Project } from "@/lib/types";

export default function ProjectsPage() {
  const [renameTarget, setRenameTarget] = useState<Project | null>(null);
  const { data: projects, isLoading, error } = useQuery({
    queryKey: ["projects"],
    queryFn: fetchProjects,
  });

  if (isLoading) {
    return (
      <div className="space-y-6">
        <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <div>
            <Skeleton className="h-8 w-40" />
            <Skeleton className="mt-2 h-4 w-64" />
          </div>
        </div>
        <div className="grid gap-4 md:grid-cols-2 md:gap-5 lg:grid-cols-3">
          {[1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-40 rounded-xl" />
          ))}
        </div>
      </div>
    );
  }

  if (error) {
    return (
      <div className="rounded-xl border border-destructive/40 bg-destructive/10 p-4 text-sm text-destructive">
        Failed to load projects. Make sure the backend is running.
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0 space-y-1">
          <h1 className="text-3xl font-bold tracking-tight">Projects</h1>
          <p className="max-w-xl text-sm text-muted-foreground leading-relaxed">
            Manage your MCP projects and skill repositories.
          </p>
        </div>
        <CreateProjectDialog />
      </div>
      {projects && projects.length > 0 ? (
        <div className="grid items-stretch gap-4 md:grid-cols-2 md:gap-5 lg:grid-cols-3">
          {projects.map((project) => (
            <ProjectCard
              key={project.id}
              project={project}
              onRequestRename={() => setRenameTarget(project)}
            />
          ))}
        </div>
      ) : (
        <div
          className={cn(
            "flex flex-col items-center justify-center gap-5 rounded-xl border-dashed px-6 py-12 text-center",
            glassSurfaceClasses("subtle")
          )}
        >
          <div className="max-w-sm space-y-2">
            <p className="text-muted-foreground text-base font-medium">
              No projects yet.
            </p>
            <p className="text-muted-foreground text-sm leading-relaxed">
              Create your first project to get started.
            </p>
          </div>
          <CreateProjectDialog />
        </div>
      )}
      <RenameProjectDialog
        project={renameTarget}
        open={renameTarget != null}
        onOpenChange={(open) => {
          if (!open) setRenameTarget(null);
        }}
      />
    </div>
  );
}
