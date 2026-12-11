import { useMemo } from "react";
import { Slash, Square } from "lucide-react";
import { toast } from "sonner";
import { Context, ContextContent, ContextContentBody, ContextContentHeader, ContextTrigger } from "@/components/ai-elements/context";
import {
  PromptInput,
  PromptInputBody,
  PromptInputButton,
  PromptInputFooter,
  PromptInputHeader,
  PromptInputSelect,
  PromptInputSelectContent,
  PromptInputSelectItem,
  PromptInputSelectTrigger,
  PromptInputSelectValue,
  PromptInputSubmit,
  PromptInputTextarea,
  PromptInputTools,
  usePromptInputController,
} from "@/components/ai-elements/prompt-input";
import { Kbd } from "@/components/ui/kbd";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { WorkbenchService, type ConfigOption, type State } from "@/lib/api";
import { canPrompt, isStarting, statusLabel, steerVerb } from "@/lib/format";
import { errorText } from "@/lib/store";
import { cn } from "@/lib/utils";

/** The categories shown first, in this order; anything else follows. */
const optionOrder = ["mode", "model", "thought_level", "speed"];

export function Composer({ session }: { session: State }) {
  const controller = usePromptInputController();
  const text = controller.textInput.value;
  const working = session.working > 0;
  const ready = canPrompt(session);
  const verb = steerVerb(session.steering);

  const options = useMemo(
    () =>
      [...(session.options ?? [])]
        .filter((o) => o.type === "select" && (o.choices?.length ?? 0) > 1)
        .sort((a, b) => rank(a) - rank(b)),
    [session.options],
  );
  const hasModeOption = options.some((o) => o.category === "mode");
  const commands = useMemo(() => {
    const m = text.match(/^\/(\S*)$/);
    if (!m) return [];
    return (session.commands ?? []).filter((c) => c.name.toLowerCase().startsWith(m[1].toLowerCase())).slice(0, 8);
  }, [text, session.commands]);

  const send = async (value: string) => {
    if (!value.trim()) return;
    try {
      await WorkbenchService.Prompt(session.id, value);
    } catch (e) {
      controller.textInput.setInput(value);
      toast.error(errorText(e));
    }
  };

  const stop = () => WorkbenchService.Cancel(session.id).catch((e) => toast.error(errorText(e)));

  return (
    <PromptInput onSubmit={(m) => send(m.text)} className="bg-background">
      {commands.length > 0 && (
        <PromptInputHeader className="w-full flex-col items-stretch gap-0 border-b p-1">
          {commands.map((c) => (
            <button
              key={c.name}
              type="button"
              className="flex items-baseline gap-3 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent"
              onClick={() => controller.textInput.setInput(`/${c.name} `)}
            >
              <span className="font-mono">/{c.name}</span>
              <span className="truncate text-muted-foreground text-xs">{c.description}</span>
            </button>
          ))}
        </PromptInputHeader>
      )}
      <PromptInputBody>
        <PromptInputTextarea
          disabled={!ready}
          placeholder={
            !ready
              ? isStarting(session)
                ? `${statusLabel(session)}…`
                : statusLabel(session)
              : working
                ? `${verb.label} the agent. ${verb.hint}.`
                : "Ask the agent to do something in the repository"
          }
          onKeyDown={(e) => {
            if (e.key === "Tab" && commands.length > 0) {
              e.preventDefault();
              controller.textInput.setInput(`/${commands[0].name} `);
            }
            if (e.key === "Escape" && working) {
              e.preventDefault();
              void stop();
            }
          }}
        />
      </PromptInputBody>
      <PromptInputFooter>
        <PromptInputTools className="min-w-0 flex-wrap">
          {options.map((o) => (
            <OptionSelect key={o.id} session={session} option={o} />
          ))}
          {!hasModeOption && (session.modes?.length ?? 0) > 1 && (
            <PromptInputSelect
              value={session.mode}
              onValueChange={(v) => WorkbenchService.SetMode(session.id, v).catch((e) => toast.error(errorText(e)))}
            >
              <PromptInputSelectTrigger className="h-8 text-xs" title="Mode">
                <PromptInputSelectValue />
              </PromptInputSelectTrigger>
              <PromptInputSelectContent>
                {session.modes!.map((m) => (
                  <PromptInputSelectItem key={m.value} value={m.value}>
                    {m.name}
                  </PromptInputSelectItem>
                ))}
              </PromptInputSelectContent>
            </PromptInputSelect>
          )}
          {(session.commands?.length ?? 0) > 0 && (
            <PromptInputButton tooltip="Slash commands" onClick={() => controller.textInput.setInput("/")} disabled={!ready}>
              <Slash />
            </PromptInputButton>
          )}
        </PromptInputTools>
        <div className="flex items-center gap-1.5">
          <Usage session={session} />
          {working && (
            <Tooltip>
              <TooltipTrigger asChild>
                <PromptInputButton variant="outline" onClick={stop} aria-label="Stop">
                  <Square className="fill-current" />
                </PromptInputButton>
              </TooltipTrigger>
              <TooltipContent>
                Stop the turn <Kbd>Esc</Kbd>
              </TooltipContent>
            </Tooltip>
          )}
          {working ? (
            <Tooltip>
              <TooltipTrigger asChild>
                <PromptInputSubmit size="sm" className="px-3" disabled={!text.trim()}>
                  {verb.label}
                </PromptInputSubmit>
              </TooltipTrigger>
              <TooltipContent>{verb.hint}</TooltipContent>
            </Tooltip>
          ) : (
            <PromptInputSubmit disabled={!ready || !text.trim()} />
          )}
        </div>
      </PromptInputFooter>
    </PromptInput>
  );
}

function rank(o: ConfigOption): number {
  const i = optionOrder.indexOf(o.category ?? "");
  return i < 0 ? optionOrder.length : i;
}

function OptionSelect({ session, option }: { session: State; option: ConfigOption }) {
  return (
    <PromptInputSelect
      value={option.value}
      onValueChange={(v) => WorkbenchService.SetOption(session.id, option.id, v).catch((e) => toast.error(errorText(e)))}
    >
      <PromptInputSelectTrigger className="h-8 max-w-48 text-xs" title={option.name}>
        <PromptInputSelectValue />
      </PromptInputSelectTrigger>
      <PromptInputSelectContent className="max-w-80">
        {(option.choices ?? []).map((c) => (
          <PromptInputSelectItem key={c.value} value={c.value} className="flex-col items-start">
            <span>{c.name}</span>
            {c.description && <span className="text-muted-foreground text-xs">{c.description}</span>}
          </PromptInputSelectItem>
        ))}
      </PromptInputSelectContent>
    </PromptInputSelect>
  );
}

/** Context used, and cost when the agent reports it. */
function Usage({ session }: { session: State }) {
  const u = session.usage;
  if (!u || !u.size) return null;
  return (
    <Context usedTokens={u.used} maxTokens={u.size}>
      <ContextTrigger size="sm" className={cn("h-8")} />
      <ContextContent>
        <ContextContentHeader />
        <ContextContentBody>
          <div className="flex justify-between text-xs">
            <span className="text-muted-foreground">Tokens in context</span>
            <span className="font-mono tabular-nums">
              {u.used.toLocaleString()} / {u.size.toLocaleString()}
            </span>
          </div>
          {u.cost > 0 && (
            <div className="mt-2 flex justify-between text-xs">
              <span className="text-muted-foreground">Cost so far</span>
              <span className="font-mono tabular-nums">
                {u.cost.toLocaleString(undefined, { style: "currency", currency: u.currency || "USD", maximumFractionDigits: 4 })}
              </span>
            </div>
          )}
        </ContextContentBody>
      </ContextContent>
    </Context>
  );
}
