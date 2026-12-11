import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { parsePatchFiles } from "@pierre/diffs";
import { FileDiff } from "@pierre/diffs/react";
import { FileMinus, FilePlus, FileText, GitCommitHorizontal, RefreshCw, Upload } from "lucide-react";
import { toast } from "sonner";
import { Commit, CommitAuthor, CommitAuthorAvatar, CommitHash, CommitHeader, CommitInfo, CommitMessage, CommitMetadata, CommitSeparator, CommitTimestamp } from "@/components/ai-elements/commit";
import { FileTree, FileTreeFile, FileTreeFolder } from "@/components/ai-elements/file-tree";
import { Button } from "@/components/ui/button";
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Spinner } from "@/components/ui/spinner";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { Status, WorkbenchService, type Diff, type DiffFile, type Project, type State } from "@/lib/api";
import { isStarting } from "@/lib/format";
import { errorText } from "@/lib/store";
import { useTheme } from "@/lib/theme";

type Props = { session: State; project?: Project };

export function DiffPanel({ session, project }: Props) {
  const theme = useTheme();
  const [diff, setDiff] = useState<Diff | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [layout, setLayout] = useState<"unified" | "split">("unified");
  const [selected, setSelected] = useState<string>();
  const refs = useRef<Record<string, HTMLDivElement | null>>({});

  const canDiff =
    session.status === Status.StatusReady ||
    session.status === Status.StatusWorking ||
    session.status === Status.StatusDisconnected;

  useEffect(() => {
    setDiff(null);
    setError("");
    setSelected(undefined);
  }, [session.id]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setDiff(await WorkbenchService.Diff(session.id));
      setError("");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setLoading(false);
    }
  }, [session.id]);

  // Refresh when the session becomes ready or a turn ends, so the panel follows the agent.
  useEffect(() => {
    if (canDiff && session.working === 0) void load();
  }, [canDiff, load, session.working]);

  const files = useMemo(() => (diff?.patch ? parsePatchFiles(diff.patch).flatMap((p) => p.files) : []), [diff?.patch]);
  const stats = useMemo(() => new Map((diff?.files ?? []).map((f) => [f.path, f])), [diff?.files]);

  const apply = async () => {
    try {
      await WorkbenchService.Apply(session.id);
      toast.success(`Applied to ${project?.path}`, { description: "The changes are uncommitted in your checkout." });
    } catch (e) {
      toast.error(errorText(e));
    }
  };

  const select = (path: string) => {
    setSelected(path);
    refs.current[path]?.scrollIntoView({ behavior: "smooth", block: "start" });
  };

  const changed = diff?.files?.length ?? 0;
  return (
    <div className="flex h-full min-h-0 flex-col">
      <header className="flex h-12 shrink-0 items-center gap-2 border-b px-3">
        <div className="flex min-w-0 items-baseline gap-2 text-sm">
          <span className="font-medium">Changes</span>
          {diff && (
            <span className="font-mono text-muted-foreground text-xs tabular-nums">
              {changed} {changed === 1 ? "file" : "files"} <span className="text-success">+{diff.added}</span> <span className="text-destructive">−{diff.removed}</span>
            </span>
          )}
        </div>
        <span className="flex-1" />
        <ToggleGroup type="single" size="sm" variant="outline" value={layout} onValueChange={(v) => v && setLayout(v as "unified" | "split")}>
          <ToggleGroupItem value="unified" className="px-2 text-xs">
            Unified
          </ToggleGroupItem>
          <ToggleGroupItem value="split" className="px-2 text-xs">
            Split
          </ToggleGroupItem>
        </ToggleGroup>
        <Tooltip>
          <TooltipTrigger asChild>
            <Button variant="ghost" size="icon-sm" onClick={load} disabled={!canDiff || loading} aria-label="Refresh">
              {loading ? <Spinner /> : <RefreshCw />}
            </Button>
          </TooltipTrigger>
          <TooltipContent>Refresh</TooltipContent>
        </Tooltip>
        <Tooltip>
          <TooltipTrigger asChild>
            <span>
              <Button size="sm" onClick={apply} disabled={!project?.path || !changed}>
                <Upload />
                Apply
              </Button>
            </span>
          </TooltipTrigger>
          <TooltipContent className="max-w-64">
            {project?.path ? `Apply the changes to ${project.path}, uncommitted` : "Add the project from a local checkout to apply changes to it"}
          </TooltipContent>
        </Tooltip>
      </header>

      {!diff && isStarting(session) && (
        <Empty>
          <EmptyHeader>
            <EmptyTitle>Waiting for repository</EmptyTitle>
            <EmptyDescription>Changes will appear here once the sandbox is ready.</EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}
      {!diff && !isStarting(session) && (error || session.status === Status.StatusFailed || session.status === Status.StatusGone) && (
        <Empty>
          <EmptyHeader>
            <EmptyTitle>Changes are not available</EmptyTitle>
            <EmptyDescription>{error || session.error || "This session has no active sandbox."}</EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}
      {!error && diff && changed === 0 && (diff.commits?.length ?? 0) === 0 && (
        <Empty>
          <EmptyHeader>
            <EmptyTitle>No changes yet</EmptyTitle>
            <EmptyDescription>What the agent changes in the repository appears here, committed or not.</EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}

      {diff && (changed > 0 || (diff.commits?.length ?? 0) > 0) && (
        <Tabs defaultValue="files" className="flex min-h-0 flex-1 flex-col gap-0">
          <TabsList variant="line" className="mx-3 mt-2 shrink-0">
            <TabsTrigger value="files">Files {changed > 0 && <span className="text-muted-foreground">{changed}</span>}</TabsTrigger>
            <TabsTrigger value="commits">Commits {(diff.commits?.length ?? 0) > 0 && <span className="text-muted-foreground">{diff.commits!.length}</span>}</TabsTrigger>
          </TabsList>
          <TabsContent value="files" className="flex min-h-0 flex-1">
            <div className="w-56 shrink-0 overflow-auto border-r p-2">
              <ChangedFiles files={diff.files ?? []} selected={selected} onSelect={select} />
            </div>
            <ScrollArea className="min-w-0 flex-1">
              <div className="space-y-3 p-3">
                {files.map((f) => {
                  const st = stats.get(f.name);
                  return (
                    <div key={f.name} ref={(el) => void (refs.current[f.name] = el)} className="overflow-hidden rounded-lg border">
                      <FileDiff
                        fileDiff={f}
                        options={{ diffStyle: layout, themeType: theme, theme: { dark: "pierre-dark", light: "pierre-light" }, stickyHeader: false, overflow: "scroll" }}
                        renderHeaderMetadata={() =>
                          st && !st.binary ? (
                            <span className="font-mono text-xs tabular-nums">
                              <span className="text-success">+{st.added}</span> <span className="text-destructive">−{st.removed}</span>
                            </span>
                          ) : null
                        }
                      />
                    </div>
                  );
                })}
              </div>
            </ScrollArea>
          </TabsContent>
          <TabsContent value="commits" className="min-h-0 flex-1 overflow-auto p-3">
            <div className="space-y-2">
              {(diff.commits ?? []).map((c) => (
                <Commit key={c.hash}>
                  <CommitHeader>
                    <CommitAuthor>
                      <CommitAuthorAvatar initials={initials(c.author)} />
                    </CommitAuthor>
                    <CommitInfo>
                      <CommitMessage>{c.subject}</CommitMessage>
                      <CommitMetadata>
                        <CommitHash>{c.hash.slice(0, 7)}</CommitHash>
                        <CommitSeparator />
                        <span>{c.author}</span>
                        <CommitSeparator />
                        <CommitTimestamp date={new Date(c.at)} />
                      </CommitMetadata>
                    </CommitInfo>
                  </CommitHeader>
                </Commit>
              ))}
              {(diff.commits?.length ?? 0) === 0 && (
                <div className="flex items-center gap-2 p-2 text-muted-foreground text-sm">
                  <GitCommitHorizontal className="size-4" />
                  The agent has not committed; its changes are in the working tree.
                </div>
              )}
            </div>
          </TabsContent>
        </Tabs>
      )}
    </div>
  );
}

type Node = { name: string; path: string; children: Map<string, Node>; file?: DiffFile };

/** The changed files as a tree, folders first. */
function ChangedFiles({ files, selected, onSelect }: { files: DiffFile[]; selected?: string; onSelect: (path: string) => void }) {
  const { root, folders } = useMemo(() => {
    const root: Node = { name: "", path: "", children: new Map() };
    const folders = new Set<string>();
    for (const f of files) {
      const parts = f.path.split("/");
      let node = root;
      parts.forEach((part, i) => {
        const path = parts.slice(0, i + 1).join("/");
        if (!node.children.has(part)) node.children.set(part, { name: part, path, children: new Map() });
        node = node.children.get(part)!;
        if (i < parts.length - 1) folders.add(path);
      });
      node.file = f;
    }
    return { root, folders };
  }, [files]);

  const render = (node: Node) =>
    [...node.children.values()]
      .sort((a, b) => Number(!!a.file) - Number(!!b.file) || a.name.localeCompare(b.name))
      .map((n) =>
        n.file ? (
          <FileTreeFile key={n.path} path={n.path} name={n.name} icon={fileIcon(n.file)} />
        ) : (
          <FileTreeFolder key={n.path} path={n.path} name={n.name}>
            {render(n)}
          </FileTreeFolder>
        ),
      );

  return (
    <FileTree defaultExpanded={folders} selectedPath={selected} onSelect={(p) => (files.some((f) => f.path === p) ? onSelect(p) : undefined)} className="border-0 bg-transparent text-xs">
      {render(root)}
    </FileTree>
  );
}

function fileIcon(f: DiffFile) {
  if (f.status === "added") return <FilePlus className="size-3.5 text-success" />;
  if (f.status === "deleted") return <FileMinus className="size-3.5 text-destructive" />;
  return <FileText className="size-3.5 text-muted-foreground" />;
}

function initials(name: string): string {
  return name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((p) => p[0]!.toUpperCase())
    .join("");
}
