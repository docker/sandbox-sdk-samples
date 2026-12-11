import { useState } from "react";
import { GitCompareArrows, MoreHorizontal, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { Conversation, ConversationContent, ConversationEmptyState, ConversationScrollButton } from "@/components/ai-elements/conversation";
import { PromptInputProvider } from "@/components/ai-elements/prompt-input";
import { Shimmer } from "@/components/ai-elements/shimmer";
import { Composer } from "@/components/composer";
import { DiffPanel } from "@/components/diff-panel";
import { StatusDot } from "@/components/status-dot";
import { Transcript } from "@/components/transcript";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { ResizableHandle, ResizablePanel, ResizablePanelGroup } from "@/components/ui/resizable";
import { SidebarTrigger, useSidebar } from "@/components/ui/sidebar";
import { Toggle } from "@/components/ui/toggle";
import { Status, WorkbenchService, type State } from "@/lib/api";
import { isStarting, statusLabel } from "@/lib/format";
import { errorText, useWorkbench } from "@/lib/store";

export function SessionView({ session }: { session: State }) {
  const items = useWorkbench((s) => s.items[session.id]) ?? [];
  const project = useWorkbench((s) => s.projects.find((p) => p.id === session.projectId));
  const agent = useWorkbench((s) => s.agents.find((a) => a.id === session.agentId));
  const [showDiff, setShowDiff] = useState(true);
  const [confirming, setConfirming] = useState(false);
  const { select, refreshProjects } = useWorkbench();
  const { open: sidebarOpen, isMobile } = useSidebar();

  const remove = async () => {
    try {
      await WorkbenchService.DeleteSession(session.id);
      await select(null);
      await refreshProjects();
    } catch (e) {
      toast.error(errorText(e));
    }
  };

  const conversation = (
    <div className="flex h-full min-h-0 flex-col">
      <Conversation className="min-h-0 flex-1">
        <ConversationContent className="mx-auto w-full max-w-3xl gap-5 px-6 py-6">
          {items.length === 0 ? (
            <ConversationEmptyState
              title={
                isStarting(session) || session.status === Status.StatusFailed || session.status === Status.StatusGone
                  ? statusLabel(session)
                  : "Start the conversation"
              }
              description={
                isStarting(session)
                  ? `${agent?.name ?? "The agent"} gets a sandbox of its own with ${project?.repo ?? "the repository"} cloned in.`
                  : session.status === Status.StatusReady
                    ? `${agent?.name ?? "The agent"} works in ${project?.repo ?? "the repository"} inside its sandbox.`
                    : (session.error || statusLabel(session))
              }
              icon={isStarting(session) ? <Shimmer duration={1.6}>{statusLabel(session)}</Shimmer> : undefined}
            />
          ) : (
            <Transcript session={session} items={items} />
          )}
        </ConversationContent>
        <ConversationScrollButton />
      </Conversation>
      <div className="mx-auto w-full max-w-3xl px-6 pb-5">
        {session.error && items.length > 0 && <p className="mb-2 text-destructive text-sm">{session.error}</p>}
        <PromptInputProvider>
          <Composer session={session} />
        </PromptInputProvider>
      </div>
    </div>
  );

  return (
    <div className="flex h-full min-h-0 flex-col">
      <header className={`app-drag flex h-12 shrink-0 items-center gap-2 border-b px-3 transition-[padding] duration-200 ${!sidebarOpen || isMobile ? "pl-20" : ""}`}>
        <SidebarTrigger />
        <div className="flex min-w-0 flex-1 items-baseline gap-2">
          <h1 className="truncate font-medium text-sm">{session.title || "New session"}</h1>
          <span className="hidden truncate font-mono text-muted-foreground text-xs md:inline">{project?.repo}</span>
        </div>
        <span className="flex items-center gap-1.5 text-muted-foreground text-xs">
          <StatusDot state={session} />
          {statusLabel(session)}
        </span>
        <span className="text-muted-foreground text-xs">
          · {agent?.name} on {session.target === "local" ? "this machine" : "Docker's cloud"}
        </span>
        <Toggle size="sm" pressed={showDiff} onPressedChange={setShowDiff} aria-label="Show changes" className="ml-2">
          <GitCompareArrows />
          Changes
        </Toggle>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon-sm" aria-label="Session actions">
              <MoreHorizontal />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-64">
            <DropdownMenuLabel className="font-normal text-muted-foreground text-xs">
              {session.adapter && <div>{session.adapter}</div>}
              {session.sandboxId && <div className="font-mono">{session.sandboxId}</div>}
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" onClick={() => setConfirming(true)}>
              <Trash2 />
              Delete session and sandbox
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </header>

      <div className="min-h-0 flex-1">
        {showDiff ? (
          <ResizablePanelGroup orientation="horizontal">
            <ResizablePanel defaultSize="58" minSize="35">
              {conversation}
            </ResizablePanel>
            <ResizableHandle />
            <ResizablePanel defaultSize="42" minSize="25">
              <DiffPanel session={session} project={project} />
            </ResizablePanel>
          </ResizablePanelGroup>
        ) : (
          conversation
        )}
      </div>

      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete this session?</AlertDialogTitle>
            <AlertDialogDescription>Its sandbox is deleted with everything the agent did in it. Apply or push the changes first if you want to keep them.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction variant="destructive" onClick={remove}>
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
