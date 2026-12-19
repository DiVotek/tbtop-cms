import type { ReactNode } from "react";

// The demo's UI kit for live components, @site/ui: the developer's
// primitives, which the agent composes. Its d.ts for the agent is
// go-demo/host/live.go's uiTypes; keep the two together.

export function Container({ children }: { children?: ReactNode }) {
    return <div className="mx-auto max-w-5xl px-4">{children}</div>;
}

export function Button({
    children,
    variant = "primary",
    type = "button",
    onClick,
    disabled,
}: {
    children?: ReactNode;
    variant?: "primary" | "ghost";
    type?: "button" | "submit";
    onClick?: () => void;
    disabled?: boolean;
}) {
    const look = variant === "primary" ? "bg-black text-white" : "border border-black text-black";
    return (
        <button type={type} onClick={onClick} disabled={disabled} className={`rounded px-4 py-2 ${look}`} data-ui="button">
            {children}
        </button>
    );
}

export function Card({ title, href, children }: { title: string; href?: string; children?: ReactNode }) {
    return (
        <article className="rounded-lg border p-4" data-ui="card">
            <h3 className="font-semibold">{href ? <a href={href}>{title}</a> : title}</h3>
            {children}
        </article>
    );
}
