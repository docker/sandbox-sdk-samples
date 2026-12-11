import { memo, useMemo } from "react";
import { MultiFileDiff } from "@pierre/diffs/react";
import { AlertTriangle, CheckCircle2, Circle, CircleDot, FileCode2, Info, OctagonX } from "lucide-react";
import { Confirmation, ConfirmationAccepted, ConfirmationAction, ConfirmationActions, ConfirmationRejected, ConfirmationRequest, ConfirmationTitle } from "@/components/ai-elements/confirmation";
import { Message, MessageContent, MessageResponse } from "@/components/ai-elements/message";
import { Plan, PlanContent, PlanHeader, PlanTitle, PlanTrigger } from "@/components/ai-elements/plan";
import { Reasoning, ReasoningContent, ReasoningTrigger } from "@/components/ai-elements/reasoning";
import { Shimmer } from "@/components/ai-elements/shimmer";
import { Tool, ToolContent, ToolHeader } from "@/components/ai-elements/tool";
import { Badge } from "@/components/ui/badge";
import { ItemKind, WorkbenchService, type Item, type State, type ToolCall, type ToolContent as ToolContentItem } from "@/lib/api";
import { shortPath, steerVerb } from "@/lib/format";
import { errorText } from "@/lib/store";
import { cn } from "@/lib/utils";
import { toast } from "sonner";
import { useTheme } from "@/lib/theme";

type Props = { session: State; items: Item[] };

/** The conversation, item by item; the last streaming item is marked so it animates. */
export function Transcript({ session, items }: Props) {
  const working = session.working > 0;
  return (
    <>
      {items.map((item, i) => (
        <ItemView key={item.id} item={item} session={session} streaming={working && i === items.length - 1} />
      ))}
      {working && items[items.length - 1]?.kind !== ItemKind.ItemAgent && (
        <div className="py-1 text-muted-foreground text-sm">
          <Shimmer duration={1.6}>Working</Shimmer>
        </div>
      )}
    </>
  );
}

const ItemView = memo(function ItemView({ item, session, streaming }: { item: Item; session: State; streaming: boolean }) {
  switch (item.kind) {
    case ItemKind.ItemUser:
      return <UserMessage item={item} session={session} />;
    case ItemKind.ItemAgent:
      return (
        <Message from="assistant">
          <MessageContent>
            <MessageResponse>{item.text ?? ""}</MessageResponse>
          </MessageContent>
        </Message>
      );
    case ItemKind.ItemThought:
      return (
        <Reasoning isStreaming={streaming} defaultOpen={false}>
          <ReasoningTrigger />
          <ReasoningContent>{item.text ?? ""}</ReasoningContent>
        </Reasoning>
      );
    case ItemKind.ItemTool:
      return item.tool ? <ToolView tool={item.tool} /> : null;
    case ItemKind.ItemPlan:
      return <PlanView item={item} streaming={session.working > 0} />;
    case ItemKind.ItemPermission:
      return <PermissionView item={item} session={session} />;
    case ItemKind.ItemNotice:
      return <NoticeView item={item} />;
    case ItemKind.ItemTurn:
      return <TurnView item={item} />;
  }
  return null;
});

function UserMessage({ item, session }: { item: Item; session: State }) {
  return (
    <Message from="user">
      <MessageContent>
        <div className="whitespace-pre-wrap">{item.text}</div>
      </MessageContent>
      {item.steer && (
        <span className="self-end text-muted-foreground text-xs" title={steerVerb(session.steering).hint}>
          Sent while working · {steerVerb(session.steering).label.toLowerCase()}
        </span>
      )}
    </Message>
  );
}

const toolStates = {
  pending: "input-streaming",
  in_progress: "input-available",
  completed: "output-available",
  failed: "output-error",
} as const;

function ToolView({ tool }: { tool: ToolCall }) {
  const state = toolStates[tool.status as keyof typeof toolStates] ?? "input-available";
  const diffs = (tool.content ?? []).filter((c) => c.type === "diff");
  const texts = (tool.content ?? []).filter((c) => c.type === "text" && c.text);
  const output = tool.output && !texts.some((t) => t.text === tool.output) ? tool.output : "";
  const hasBody = diffs.length > 0 || texts.length > 0 || !!output || !!tool.input || (tool.locations?.length ?? 0) > 0;
  return (
    <Tool defaultOpen={diffs.length > 0 && diffs.length <= 2} className="mb-0">
      <ToolHeader type="dynamic-tool" toolName={tool.kind || "tool"} title={tool.title || tool.kind || "Tool call"} state={state} className="[&>div>span:first-of-type]:truncate" />
      {hasBody && (
        <ToolContent className="space-y-3 p-3 pt-0">
          {(tool.locations?.length ?? 0) > 0 && diffs.length === 0 && (
            <div className="flex flex-wrap gap-1.5">
              {tool.locations!.map((l) => (
                <span key={l} className="font-mono text-muted-foreground text-xs">
                  {shortPath(l)}
                </span>
              ))}
            </div>
          )}
          {diffs.map((d, i) => (
            <InlineDiff key={i} diff={d} />
          ))}
          {texts.map((t, i) => (
            <pre key={i} className="max-h-72 overflow-auto rounded-md bg-muted/60 p-3 font-mono text-xs leading-relaxed">
              {t.text}
            </pre>
          ))}
          {output && <pre className="max-h-72 overflow-auto rounded-md bg-muted/60 p-3 font-mono text-xs leading-relaxed">{output}</pre>}
          {tool.input && diffs.length === 0 && (
            <details className="text-xs">
              <summary className="cursor-pointer text-muted-foreground">Input</summary>
              <pre className="mt-2 max-h-72 overflow-auto rounded-md bg-muted/60 p-3 font-mono leading-relaxed">{tool.input}</pre>
            </details>
          )}
        </ToolContent>
      )}
    </Tool>
  );
}

/** An edit the agent made, as the adapter reported it: old and new text of one file. */
function InlineDiff({ diff }: { diff: ToolContentItem }) {
  const theme = useTheme();
  const name = shortPath(diff.path ?? "file");
  const files = useMemo(
    () => ({ oldFile: { name, contents: diff.oldText ?? "" }, newFile: { name, contents: diff.newText ?? "" } }),
    [name, diff.oldText, diff.newText],
  );
  return (
    <div className="overflow-hidden rounded-md border">
      <div className="flex items-center gap-2 border-b bg-muted/40 px-3 py-1.5 font-mono text-xs">
        <FileCode2 className="size-3.5 text-muted-foreground" />
        {name}
        {diff.newFile && <span className="text-muted-foreground">new file</span>}
      </div>
      <div className="max-h-96 overflow-auto text-xs">
        <MultiFileDiff
          oldFile={files.oldFile}
          newFile={files.newFile}
          options={{ diffStyle: "unified", disableFileHeader: true, themeType: theme, theme: { dark: "pierre-dark", light: "pierre-light" }, overflow: "wrap" }}
        />
      </div>
    </div>
  );
}

function PlanView({ item, streaming }: { item: Item; streaming: boolean }) {
  const entries = item.plan ?? [];
  const done = entries.filter((e) => e.status === "completed").length;
  return (
    <Plan isStreaming={streaming && done < entries.length} defaultOpen>
      <PlanHeader className="flex flex-row items-center justify-between gap-2">
        <PlanTitle>{`Plan · ${done} of ${entries.length} done`}</PlanTitle>
        <PlanTrigger />
      </PlanHeader>
      <PlanContent>
        <ol className="space-y-1.5 text-sm">
          {entries.map((e, i) => (
            <li key={i} className={cn("flex items-start gap-2", e.status === "completed" && "text-muted-foreground line-through decoration-muted-foreground/40")}>
              {e.status === "completed" ? (
                <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-success" />
              ) : e.status === "in_progress" ? (
                <CircleDot className="mt-0.5 size-4 shrink-0" />
              ) : (
                <Circle className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
              )}
              <span>{e.content}</span>
            </li>
          ))}
        </ol>
      </PlanContent>
    </Plan>
  );
}

/** A question from the agent before it acts, answered with one of the options it offers. */
function PermissionView({ item, session }: { item: Item; session: State }) {
  const p = item.permission!;
  const chosen = p.options?.find((o) => o.id === p.selected);
  const answered = !!p.selected || !!p.cancelled;
  const approved = !!chosen && chosen.kind.startsWith("allow");
  const state = !answered ? "approval-requested" : approved ? "approval-responded" : "output-denied";
  const answer = (optionId: string) =>
    WorkbenchService.Answer(session.id, item.id, optionId).catch((e) => toast.error(errorText(e)));
  return (
    <Confirmation approval={answered ? { id: item.id, approved } : { id: item.id }} state={state}>
      <ConfirmationTitle>
        <span className="font-medium">{p.title || "The agent asks before it continues"}</span>
        {p.input && <pre className="mt-2 max-h-40 overflow-auto rounded bg-muted/60 p-2 font-mono text-xs">{p.input}</pre>}
      </ConfirmationTitle>
      <ConfirmationRequest>
        <ConfirmationActions>
          {(p.options ?? []).map((o) => (
            <ConfirmationAction key={o.id} variant={o.kind.startsWith("allow") ? (o.kind === "allow_once" ? "default" : "outline") : "outline"} onClick={() => answer(o.id)}>
              {o.name}
            </ConfirmationAction>
          ))}
        </ConfirmationActions>
      </ConfirmationRequest>
      <ConfirmationAccepted>
        <span className="text-muted-foreground text-sm">{chosen?.name ?? "Allowed"}</span>
      </ConfirmationAccepted>
      <ConfirmationRejected>
        <span className="text-muted-foreground text-sm">{p.cancelled ? "Cancelled" : (chosen?.name ?? "Declined")}</span>
      </ConfirmationRejected>
    </Confirmation>
  );
}

function NoticeView({ item }: { item: Item }) {
  const bad = item.severity === "error";
  const warn = item.severity === "warning";
  const Icon = bad ? OctagonX : warn ? AlertTriangle : Info;
  return (
    <div className={cn("flex items-start gap-2 text-sm", bad ? "text-destructive" : warn ? "text-warning" : "text-muted-foreground")}>
      <Icon className="mt-0.5 size-4 shrink-0" />
      <span className="whitespace-pre-wrap">{item.text}</span>
    </div>
  );
}

const stopReasons: Record<string, string> = {
  cancelled: "Stopped",
  max_tokens: "Stopped at the token limit",
  max_turn_requests: "Stopped at the turn limit",
  refusal: "The agent declined",
};

function TurnView({ item }: { item: Item }) {
  const t = item.turn!;
  const text = t.error ? t.error : (stopReasons[t.stopReason ?? ""] ?? t.stopReason);
  return (
    <div className="flex items-center gap-3 text-muted-foreground text-xs">
      <span className="h-px flex-1 bg-border" />
      <Badge variant={t.error ? "destructive" : "secondary"} className="font-normal">
        {text}
      </Badge>
      <span className="h-px flex-1 bg-border" />
    </div>
  );
}
