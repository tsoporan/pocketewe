/**
 * A screen as the terminal view shows it: each line without its trailing
 * spaces, and without the blank lines under the last text, so pinning to
 * the bottom lands on the agent's prompt or menu, not on empty rows.
 */
export function screenText(screen: string): string {
  const lines = screen.split("\n").map((l) => l.replace(/[ \t\r]+$/, ""));
  while (lines.length > 0 && lines[lines.length - 1] === "") lines.pop();
  return lines.join("\n");
}
