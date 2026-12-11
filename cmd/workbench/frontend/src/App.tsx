import { useCallback, useEffect, useRef, useState } from "react";
import { FolderGit2 } from "lucide-react";
import { AddProjectDialog } from "@/components/add-project-dialog";
import { AppSidebar } from "@/components/app-sidebar";
import { SessionView } from "@/components/session-view";
import { Button } from "@/components/ui/button";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { SidebarInset, SidebarProvider, SidebarTrigger, useSidebar } from "@/components/ui/sidebar";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";
import { subscribe, useSelectedSession, useWorkbench } from "@/lib/store";
import { ThemeSync } from "@/lib/theme";

const SIDEBAR_WIDTH_KEY = "workbench:sidebar-width";
const SIDEBAR_DEFAULT = 256;
const SIDEBAR_MIN = 200;
const SIDEBAR_MAX = 480;

function clampWidth(w: number): number {
  return Math.min(SIDEBAR_MAX, Math.max(SIDEBAR_MIN, Math.round(w)));
}

function readSidebarWidth(): number {
  try {
    const saved = Number(localStorage.getItem(SIDEBAR_WIDTH_KEY));
    if (Number.isFinite(saved) && saved > 0) return clampWidth(saved);
  } catch {}
  return SIDEBAR_DEFAULT;
}

function useSidebarResize() {
  const [width, setWidth] = useState(readSidebarWidth);
  const [resizing, setResizing] = useState(false);
  const widthRef = useRef(width);
  widthRef.current = width;

  const onResizeStart = useCallback((e: React.PointerEvent) => {
    e.preventDefault();
    const startX = e.clientX;
    const startWidth = widthRef.current;
    setResizing(true);
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";

    const onMove = (ev: PointerEvent) => {
      const next = clampWidth(startWidth + (ev.clientX - startX));
      widthRef.current = next;
      setWidth(next);
    };
    const onEnd = () => {
      setResizing(false);
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
      try {
        localStorage.setItem(SIDEBAR_WIDTH_KEY, String(widthRef.current));
      } catch {}
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onEnd);
      window.removeEventListener("pointercancel", onEnd);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onEnd);
    window.addEventListener("pointercancel", onEnd);
  }, []);

  const onResizeReset = useCallback(() => {
    widthRef.current = SIDEBAR_DEFAULT;
    setWidth(SIDEBAR_DEFAULT);
    try {
      localStorage.removeItem(SIDEBAR_WIDTH_KEY);
    } catch {}
  }, []);

  return { width, resizing, onResizeStart, onResizeReset };
}

export default function App() {
  const load = useWorkbench((s) => s.load);
  const session = useSelectedSession();
  const { width, resizing, onResizeStart, onResizeReset } = useSidebarResize();

  useEffect(() => {
    const off = subscribe();
    void load();
    return off;
  }, [load]);

  return (
    <TooltipProvider delayDuration={300}>
      <ThemeSync />
      <SidebarProvider
        className="h-full"
        data-resizing={resizing || undefined}
        style={{ "--sidebar-width": `${width}px` } as React.CSSProperties}
      >
        <AppSidebar onResizeStart={onResizeStart} onResizeReset={onResizeReset} />
        <SidebarInset className="min-h-0 overflow-hidden">{session ? <SessionView key={session.id} session={session} /> : <Welcome />}</SidebarInset>
      </SidebarProvider>
      <Toaster position="bottom-right" />
    </TooltipProvider>
  );
}

function Welcome() {
  const projects = useWorkbench((s) => s.projects);
  const [adding, setAdding] = useState(false);
  const { open: sidebarOpen, isMobile } = useSidebar();
  return (
    <div className="flex h-full flex-col">
      <header className={`app-drag flex h-12 shrink-0 items-center border-b px-3 transition-[padding] duration-200 ${!sidebarOpen || isMobile ? "pl-20" : ""}`}>
        <SidebarTrigger />
      </header>
      <Empty className="flex-1">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <FolderGit2 />
          </EmptyMedia>
          <EmptyTitle>{projects.length ? "Pick a session, or start one" : "Add a project to start"}</EmptyTitle>
          <EmptyDescription>
            A session runs Claude Code, Codex or Docker Agent on a GitHub repository, in a sandbox of its own. Hover a project and press + to start one.
          </EmptyDescription>
        </EmptyHeader>
        {!projects.length && (
          <EmptyContent>
            <Button onClick={() => setAdding(true)}>Add a project</Button>
          </EmptyContent>
        )}
      </Empty>
      <AddProjectDialog open={adding} onOpenChange={setAdding} />
    </div>
  );
}
