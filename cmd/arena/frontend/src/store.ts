import { useCallback, useEffect, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import { ArenaEvent, ArenaJudge, ArenaLane, ArenaRace, ArenaService, Event, LaneView, RaceView, normalizeRace } from "./api";

export type LaneEvents = Record<string, Event[]>;

/** Upserts an event by id: a later form of a step (a tool call completing) replaces the earlier one, keeping what it lacks. */
function upsert(list: Event[], e: Event): Event[] {
  const i = list.findIndex((x) => x.id === e.id);
  if (i < 0) return [...list, e];
  const prev = list[i];
  const merged: Event = { ...prev, ...e, detail: e.detail || prev.detail, files: e.files?.length ? e.files : prev.files, at: prev.at };
  const next = list.slice();
  next[i] = merged;
  return next;
}

/** The live state of the current race, fed by the Go side's events. */
export function useRace() {
  const [race, setRace] = useState<RaceView | null>(null);
  const [events, setEvents] = useState<LaneEvents>({});
  const raceId = useRef<string | null>(null);

  const adopt = useCallback(async (wire: Parameters<typeof normalizeRace>[0] | null) => {
    const view = wire ? normalizeRace(wire) : null;
    raceId.current = view?.id ?? null;
    setRace(view);
    if (!view) {
      setEvents({});
      return;
    }
    const entries = await Promise.all(view.lanes.map(async (l) => [l.id, (await ArenaService.LaneEvents(l.id)) ?? []] as const));
    if (raceId.current === view.id) setEvents(Object.fromEntries(entries));
  }, []);

  useEffect(() => {
    ArenaService.Current().then(adopt);

    const offs = [
      Events.On(ArenaRace, (ev) => {
        const view = normalizeRace(ev.data);
        if (view.id !== raceId.current) {
          raceId.current = view.id;
          setEvents({});
        }
        setRace(view);
      }),
      Events.On(ArenaLane, (ev) => {
        const lane: LaneView = ev.data;
        setRace((r) => (r ? { ...r, lanes: r.lanes.map((l) => (l.id === lane.id ? lane : l)) } : r));
      }),
      Events.On(ArenaEvent, (ev) => {
        const { laneId, event } = ev.data;
        setEvents((all) => ({ ...all, [laneId]: upsert(all[laneId] ?? [], event) }));
      }),
      Events.On(ArenaJudge, (ev) => {
        const delta = ev.data;
        setRace((r) => (r ? { ...r, judgeText: r.judgeText + delta } : r));
      }),
    ];
    return () => offs.forEach((off) => off());
  }, [adopt]);

  const start = useCallback(
    async (...args: Parameters<typeof ArenaService.StartRace>) => {
      const view = await ArenaService.StartRace(...args);
      await adopt(view);
    },
    [adopt],
  );

  return { race, events, start, clear: () => adopt(null) };
}

/** Re-renders every `ms` so running clocks tick. */
export function useNow(ms = 1000): number {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), ms);
    return () => clearInterval(t);
  }, [ms]);
  return now;
}
