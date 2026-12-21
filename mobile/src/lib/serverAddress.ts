// The example host is a placeholder. It must not be submitted on first
// launch or inserted into an address as the user begins typing.
export const EXAMPLE_SERVER = "https://movienight.example.com";

export function initialAddress(server?: string | null): string {
  const value = server?.trim() ?? "";
  return normalizeServer(value).toLowerCase() === EXAMPLE_SERVER ? "" : value;
}

export function normalizeServer(input: string): string {
  let s = input.trim();
  if (!s) return "";
  if (!/^https?:\/\//i.test(s)) s = `https://${s}`;
  return s.replace(/\/+$/, "");
}
