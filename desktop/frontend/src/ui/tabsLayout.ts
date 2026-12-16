/** How many tabs fit, keeping the selected one visible: indexes of the visible tabs, in order. */
export function visibleTabs(widths: number[], available: number, moreWidth: number, selected: number): number[] {
  const all = widths.map((_, i) => i);
  if (widths.reduce((a, b) => a + b, 0) <= available) return all;
  let used = moreWidth,
    count = 0;
  while (count < widths.length && used + widths[count] <= available) {
    used += widths[count];
    count++;
  }
  const shown = all.slice(0, Math.max(count, 1));
  if (selected >= shown.length) {
    shown.pop();
    let total = moreWidth + shown.reduce((a, i) => a + widths[i], 0) + widths[selected];
    while (shown.length && total > available) {
      total -= widths[shown.pop()!];
    }
    shown.push(selected);
  }
  return shown;
}
