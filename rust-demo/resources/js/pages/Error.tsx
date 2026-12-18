export default function Error({ error }: { error: { status: number; message: string } }) {
    return (
        <main className="mx-auto max-w-xl px-6 py-24 text-center">
            <h1 className="text-5xl font-semibold">{error.status}</h1>
            <p className="mt-4 text-neutral-600">{error.message}</p>
        </main>
    );
}
