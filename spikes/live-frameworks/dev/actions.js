/** Calls a server action the developer registered in Go. Resolves to { ok: true, data } or { ok: false, errors }. */
export async function action(name, input) {
  const res = await fetch("/_actions/" + name, { method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify(input ?? {}) });
  const body = await res.json().catch(() => ({}));
  return res.ok ? { ok: true, data: body } : { ok: false, errors: body.errors ?? { _: "Request failed" } };
}
