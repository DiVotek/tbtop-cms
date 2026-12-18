import type { ContactFormProps } from "../blocks.generated";
import { useCmsForm } from "../useCmsForm";

export function ContactForm({ props }: { props: ContactFormProps }) {
    const form = useCmsForm(props, Object.fromEntries(props.fields.map((field) => [field.name, field.type === "checkbox" ? false : ""])));

    if (form.isSent) {
        return (
            <p data-testid="contact-success" className="cms-contact-form__success">
                {props.successMessage}
            </p>
        );
    }

    return (
        <form data-testid="contact-form" className="cms-contact-form" onSubmit={form.submit}>
            {form.formError ? (
                <p role="alert" data-testid="contact-error" className="cms-contact-form__error">
                    {form.formError}
                </p>
            ) : null}
            {props.heading ? <h2>{props.heading}</h2> : null}
            {form.honeypot ? (
                <div aria-hidden="true" style={{ position: "absolute", left: "-9999px" }}>
                    <input {...form.honeypot} />
                </div>
            ) : null}
            {props.fields.map((field) => (
                <label key={field.name} className="cms-contact-form__field">
                    <span>{field.label}</span>
                    {field.type === "textarea" ? (
                        <textarea required={field.required} {...form.field(field.name)} />
                    ) : field.type === "checkbox" ? (
                        <input required={field.required} {...form.checkbox(field.name)} />
                    ) : (
                        <input type={field.type} required={field.required} {...form.field(field.name)} />
                    )}
                    {form.errors[field.name] ? <em>{form.errors[field.name]}</em> : null}
                </label>
            ))}
            <button type="submit" disabled={form.processing}>
                {props.submitLabel}
            </button>
        </form>
    );
}
