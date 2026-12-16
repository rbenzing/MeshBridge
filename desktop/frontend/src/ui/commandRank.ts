// Command palette matching (04 §5.21): label, aliases and raw identifiers (e.g. hop_limit); recent items first when
// the query is empty; at most 50 results. Pure, tested with node --test.
export type Rankable = {
  id: string;
  label: string;
  aliases?: string[];
  /** Longer text (a setting's help) that finds the item last, where a word of it starts with the query. */
  text?: string;
};

const scattered = 20,
  inText = 10;

/** Score of one text for the query: prefix > word start > substring > in-order letters; 0 = no match. */
export function matchScore(text: string, query: string): number {
  const t = text.toLowerCase(),
    q = query.toLowerCase().trim();
  if (!q) return 1;
  if (t.startsWith(q)) return 100 - Math.min(50, t.length - q.length) / 10;
  const at = t.indexOf(q);
  if (at > 0) return /[\s_\-./›]/.test(t[at - 1]) ? 80 : 60;
  let i = 0;
  for (const ch of t) if (ch === q[i]) i++;
  return i === q.length ? scattered : 0;
}

export function rankCommands<T extends Rankable>(items: T[], query: string, recent: string[] = [], limit = 50): T[] {
  if (!query.trim()) {
    const order = new Map(recent.map((id, i) => [id, i]));
    return [...items].sort((a, b) => (order.get(a.id) ?? Infinity) - (order.get(b.id) ?? Infinity)).slice(0, limit);
  }
  // Letters scattered over a long raw path or help text would match nearly anything, so they only count in labels.
  const alias = (a: string) => {
    const s = matchScore(a, query);
    return s > scattered ? s * 0.95 : 0;
  };
  const text = (t: string | undefined) => (t && matchScore(t, query) >= 80 ? inText : 0);
  return items
    .map((item, i) => ({
      item,
      i,
      score: Math.max(matchScore(item.label, query), ...(item.aliases ?? []).map(alias), text(item.text)),
    }))
    .filter((x) => x.score > 0)
    .sort((a, b) => b.score - a.score || a.i - b.i)
    .slice(0, limit)
    .map((x) => x.item);
}
