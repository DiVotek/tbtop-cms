import { useForm } from "@inertiajs/react";
import type { FormEvent } from "react";

// go-demo's sign-in page: the host owns its sign-in (handlers.StoreLogin
// calls cms.SignIn), so this is the host's page, not a cms one.
export default function Login() {
    const form = useForm({ email: "", password: "", remember: false });
    const submit = (e: FormEvent) => {
        e.preventDefault();
        form.post("/admin/login", { onFinish: () => form.reset("password") });
    };

    return (
        <main className="flex min-h-screen items-center justify-center bg-muted p-4">
            <form onSubmit={submit} className="w-full max-w-sm space-y-4 rounded-lg border bg-background p-6 shadow-sm">
                <h1 className="text-lg font-semibold">Sign in</h1>
                <label className="block space-y-1 text-sm">
                    <span>Email</span>
                    <input name="email" type="email" autoComplete="username" value={form.data.email}
                        onChange={(e) => form.setData("email", e.target.value)}
                        className="w-full rounded-md border px-3 py-2" />
                    {form.errors.email && <span className="text-destructive">{form.errors.email}</span>}
                </label>
                <label className="block space-y-1 text-sm">
                    <span>Password</span>
                    <input name="password" type="password" autoComplete="current-password" value={form.data.password}
                        onChange={(e) => form.setData("password", e.target.value)}
                        className="w-full rounded-md border px-3 py-2" />
                    {form.errors.password && <span className="text-destructive">{form.errors.password}</span>}
                </label>
                <label className="flex items-center gap-2 text-sm">
                    <input type="checkbox" checked={form.data.remember}
                        onChange={(e) => form.setData("remember", e.target.checked)} />
                    <span>Remember me</span>
                </label>
                <button type="submit" disabled={form.processing}
                    className="w-full rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground">
                    Sign in
                </button>
            </form>
        </main>
    );
}
