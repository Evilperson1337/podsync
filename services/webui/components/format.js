// Display formats shared by components.

// formatDuration renders seconds as m:ss or h:mm:ss. Non-numbers are shown as given.
export function formatDuration(seconds) {
  if (typeof seconds !== "number" || !Number.isFinite(seconds) || seconds < 0) return String(seconds ?? "");
  const total = Math.round(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = String(total % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`;
}

// formatDate renders an ISO timestamp as its calendar date, YYYY-MM-DD, independent of locale.
export function formatDate(iso) {
  const match = /^\d{4}-\d{2}-\d{2}/.exec(String(iso ?? ""));
  return match ? match[0] : String(iso ?? "");
}
