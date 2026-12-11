import { useState } from "react";
import { ChevronRight, Cloud, FolderGit2, Laptop, MoreHorizontal, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useShallow } from "zustand/react/shallow";
import { AddProjectDialog } from "@/components/add-project-dialog";
import { StatusDot } from "@/components/status-dot";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupAction,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuAction,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
} from "@/components/ui/sidebar";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { WorkbenchService, type ProjectView } from "@/lib/api";
import { ago } from "@/lib/format";
import { errorText, useWorkbench } from "@/lib/store";
import { cn } from "@/lib/utils";

type AppSidebarProps = {
  onResizeStart?: (e: React.PointerEvent) => void;
  onResizeReset?: () => void;
};

export function AppSidebar({ onResizeStart, onResizeReset }: AppSidebarProps) {
  const projects = useWorkbench((s) => s.projects);
  const [adding, setAdding] = useState(false);

  return (
    <Sidebar variant="inset">
      <SidebarHeader className="app-drag h-12 justify-end pl-20">
        <span className="font-medium text-sm tracking-tight">Workbench</span>
      </SidebarHeader>
      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupLabel>Projects</SidebarGroupLabel>
          <SidebarGroupAction title="Add a project" onClick={() => setAdding(true)}>
            <Plus />
            <span className="sr-only">Add a project</span>
          </SidebarGroupAction>
          <SidebarGroupContent>
            <SidebarMenu>
              {projects.map((p) => (
                <ProjectItem key={p.id} project={p} />
              ))}
              {projects.length === 0 && (
                <SidebarMenuItem>
                  <SidebarMenuButton onClick={() => setAdding(true)} className="text-muted-foreground">
                    <Plus />
                    Add your first project
                  </SidebarMenuButton>
                </SidebarMenuItem>
              )}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>
      <SidebarFooter>
        <TargetSwitch />
      </SidebarFooter>
      {onResizeStart && (
        <div
          role="separator"
          aria-orientation="vertical"
          aria-label="Resize sidebar"
          onPointerDown={onResizeStart}
          onDoubleClick={onResizeReset}
          className="absolute inset-y-2 right-0 z-20 hidden w-2 translate-x-1/2 cursor-col-resize select-none after:absolute after:inset-y-0 after:left-1/2 after:w-0.5 after:-translate-x-1/2 after:rounded-full after:transition-colors hover:after:bg-ring/50 group-data-[collapsible=offcanvas]:hidden md:block"
        />
      )}
      <AddProjectDialog open={adding} onOpenChange={setAdding} />
    </Sidebar>
  );
}

function ProjectItem({ project }: { project: ProjectView }) {
  const { selected, select, refreshProjects, agents, target } = useWorkbench();
  const sessions = useWorkbench(useShallow((s) => (project.sessions ?? []).map((x) => s.sessions[x.id] ?? x)));
  const [open, setOpen] = useState(true);

  const start = async (agentId: string) => {
    try {
      const st = await WorkbenchService.CreateSession(project.id, agentId);
      await refreshProjects();
      setOpen(true);
      await select(st.id);
    } catch (e) {
      toast.error(errorText(e));
    }
  };

  const remove = async () => {
    try {
      await WorkbenchService.RemoveProject(project.id);
      if (sessions.some((s) => s.id === selected)) await select(null);
      await refreshProjects();
    } catch (e) {
      toast.error(errorText(e));
    }
  };

  return (
    <Collapsible open={open} onOpenChange={setOpen} asChild>
      <SidebarMenuItem>
        <CollapsibleTrigger asChild>
          <SidebarMenuButton tooltip={project.repo} className="group/project pr-14">
            <ChevronRight className={cn("size-3.5! shrink-0 text-muted-foreground transition-transform", open && "rotate-90")} />
            <FolderGit2 />
            <span className="truncate">{project.name}</span>
          </SidebarMenuButton>
        </CollapsibleTrigger>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <SidebarMenuAction showOnHover className="right-7">
              <MoreHorizontal />
              <span className="sr-only">Project actions</span>
            </SidebarMenuAction>
          </DropdownMenuTrigger>
          <DropdownMenuContent side="right" align="start" className="w-56">
            <DropdownMenuLabel className="font-mono font-normal text-muted-foreground text-xs">
              {project.repo}
              {project.ref ? `@${project.ref}` : ""}
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" onClick={remove}>
              <Trash2 />
              Remove project and its sandboxes
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <SidebarMenuAction showOnHover>
              <Plus />
              <span className="sr-only">New session</span>
            </SidebarMenuAction>
          </DropdownMenuTrigger>
          <DropdownMenuContent side="right" align="start" className="w-72">
            <DropdownMenuLabel className="flex items-center justify-between gap-2">
              <span>New session</span>
              <span className="inline-flex items-center gap-1 font-normal text-muted-foreground text-xs">
                {target === "local" ? <Laptop className="size-3" /> : <Cloud className="size-3" />}
                {target === "local" ? "Local" : "Cloud"}
              </span>
            </DropdownMenuLabel>
            {agents.map((a) => (
              <DropdownMenuItem key={a.id} onClick={() => start(a.id)} className="flex-col items-start gap-0.5">
                <span className="font-medium">{a.name}</span>
                <span className="text-muted-foreground text-xs">{a.description}</span>
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
        <CollapsibleContent>
          <SidebarMenuSub>
            {sessions.map((s) => (
              <SidebarMenuSubItem key={s.id}>
                <SidebarMenuSubButton isActive={s.id === selected} onClick={() => select(s.id)} className="h-auto py-1.5">
                  <StatusDot state={s} />
                  <span className="flex min-w-0 flex-col">
                    <span className="flex min-w-0 items-center gap-1.5">
                      <span
                        className="inline-flex shrink-0 items-center text-muted-foreground"
                        title={s.target === "local" ? "Running on this machine" : "Running on Docker's cloud"}
                        aria-label={s.target === "local" ? "Local" : "Cloud"}
                      >
                        {s.target === "local" ? <Laptop className="size-3.5" /> : <Cloud className="size-3.5" />}
                      </span>
                      <span className="truncate">{s.title || "New session"}</span>
                    </span>
                    <span className="truncate text-muted-foreground text-xs">
                      {agents.find((a) => a.id === s.agentId)?.name ?? s.agentId} · {ago(s.createdAt)}
                    </span>
                  </span>
                </SidebarMenuSubButton>
              </SidebarMenuSubItem>
            ))}
            {sessions.length === 0 && (
              <SidebarMenuSubItem>
                <span className="block px-2 py-1 text-muted-foreground text-xs">No sessions yet</span>
              </SidebarMenuSubItem>
            )}
          </SidebarMenuSub>
        </CollapsibleContent>
      </SidebarMenuItem>
    </Collapsible>
  );
}

/** Where new sessions run. Existing sessions stay where they were created. */
function TargetSwitch() {
  const { target, targets, setTarget } = useWorkbench();
  const describe = (t: "cloud" | "local") => {
    const st = targets[t];
    if (!st) return "Checking…";
    return st.available ? (t === "cloud" ? "Docker's cloud is reachable" : "The sandbox daemon on this machine is reachable") : st.error;
  };
  return (
    <div className="flex flex-col gap-2 p-1">
      <span className="px-1 text-muted-foreground text-xs">New sessions run on</span>
      <ToggleGroup
        type="single"
        variant="default"
        size="sm"
        spacing={1}
        value={target}
        onValueChange={(v) => v && setTarget(v as "cloud" | "local").catch((e) => toast.error(errorText(e)))}
        className="w-full rounded-lg border border-border bg-muted/60 p-0.5"
      >
        {(["cloud", "local"] as const).map((t) => {
          const active = target === t;
          return (
            <Tooltip key={t}>
              <TooltipTrigger asChild>
                <span className="flex flex-1">
                  <ToggleGroupItem
                    value={t}
                    className={cn(
                      "w-full gap-1.5 rounded-md",
                      active
                        ? "bg-primary text-primary-foreground shadow-xs hover:bg-primary/90 hover:text-primary-foreground data-[state=on]:bg-primary data-[state=on]:text-primary-foreground"
                        : "text-muted-foreground hover:text-foreground",
                    )}
                  >
                    {t === "cloud" ? <Cloud /> : <Laptop />}
                    {t === "cloud" ? "Cloud" : "Local"}
                    <span
                      aria-hidden
                      className={cn("size-1.5 rounded-full", !targets[t] ? "bg-muted-foreground/40" : targets[t]!.available ? "bg-success" : "bg-destructive")}
                    />
                  </ToggleGroupItem>
                </span>
              </TooltipTrigger>
              <TooltipContent side="top" className="max-w-64">
                {describe(t)}
              </TooltipContent>
            </Tooltip>
          );
        })}
      </ToggleGroup>
    </div>
  );
}
