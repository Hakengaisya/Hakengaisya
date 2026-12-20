import type { Snapshot } from "./workTopology";

export type ProjectView = { id: string; name: string; server_id: string; rooms: string[]; revision?: number };

export function projectSnapshot(data: Snapshot, id: string) {
  if (!id) return data;
  const current = data.projects?.find(p => p.id === id && p.server_id === data.server_id);
  const included = new Set(current?.rooms ?? []);
  return { ...data, rooms: data.rooms.filter(r => included.has(r.room)),
    people: data.people.flatMap(person => {
      const seats = person.seats.filter(s => included.has(s.room));
      return seats.length ? [{ ...person, seats }] : [];
    }) };
}
