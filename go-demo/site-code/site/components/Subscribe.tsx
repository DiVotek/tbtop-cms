import { subscribe } from "@site/actions";
import Button from "@site/ui/Button";
import { t } from "@tbtop/site";
import { useState } from "react";

export default function Subscribe() {
  const [email, setEmail] = useState("");
  const [state, setState] = useState("");
  async function send(e) {
    e.preventDefault();
    try {
      const { email: saved } = await subscribe({ email });
      setState(t({ uk: "Дякуємо, ", en: "Thanks, " }) + saved);
    } catch (error) {
      setState(error.errors?.email ?? error.message);
    }
  }
  return (
    <form onSubmit={send} noValidate className="my-6 flex items-center gap-2">
      <input className="rounded-lg border bg-white px-3 py-2" name="email" placeholder="you@example.com" value={email} onChange={(e) => setEmail(e.target.value)} />
      <Button type="submit">{t({ uk: "Підписатися", en: "Subscribe" })}</Button>
      <output>{state}</output>
    </form>
  );
}
