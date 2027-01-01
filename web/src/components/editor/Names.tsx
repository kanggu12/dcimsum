// What "@" can name: everything that the search finds by its name, and before a letter is typed what was looked at last.
import { useQuery } from "@tanstack/react-query";
import { type LucideIcon } from "lucide-react";
import { type ReactNode } from "react";
import { api, call } from "../../api/client";
import { recent } from "../../lib/recent";
import { useDebounced } from "../Fields";
import { hitIcon, hitPath } from "../Search";

export type Name = { href: string; name: string; where?: string; icon: LucideIcon };
const MOST = 8;

export function Names({ text, children }: { text: string; children: (names: Name[], waiting: boolean) => ReactNode }) {
  const typed = text.trim();
  const q = useDebounced(typed, 120);
  const res = useQuery({
    queryKey: ["search", "names", q],
    queryFn: () => call(api.GET("/search", { params: { query: { q, limit: 4 } } })),
    enabled: q.length > 0,
    placeholderData: (was) => was,
    staleTime: 5000,
  });
  if (!typed) return children(recent().map((s) => ({ href: hitPath({ entity: s.kind, id: s.id }), name: s.name, where: s.where, icon: hitIcon[s.kind]! })), false);
  // What begins with the letters comes before what only has them, and what is named just so before all.
  const low = q.toLowerCase();
  const rank = (n: string) => (n.toLowerCase() === low ? 0 : n.toLowerCase().startsWith(low) ? 1 : 2);
  const names = (res.data?.items ?? [])
    .filter((h) => h.name)
    .map((h) => ({ href: hitPath(h), name: h.name, where: h.where || h.detail, icon: hitIcon[h.entity]! }))
    .sort((a, b) => rank(a.name) - rank(b.name))
    .slice(0, MOST);
  return children(names, q !== typed || res.isFetching);
}
