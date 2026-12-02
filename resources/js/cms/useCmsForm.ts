import { useForm } from "@inertiajs/react";
import { type ChangeEvent, type FormEvent, useState } from "react";

/** What a form block's props carry for the visitor's submit (the cms adds both). */
export type CmsFormProps = {
    action?: string | null;
    honeypotField?: string | null;
};

type Control = HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;

/** Props for a text-like control bound to one field. */
export type CmsFieldProps = {
    name: string;
    value: string;
    onChange: (event: ChangeEvent<Control>) => void;
};

/** Props for the hidden input a bot fills; render it off screen with `aria-hidden`. */
export type CmsHoneypotProps = CmsFieldProps & { type: "text"; tabIndex: -1; autoComplete: "off" };

/**
 * A form block's submit: posts to `props.action` with the honeypot field, keeps field errors
 * and the general `form` error, and says when the submission went through.
 */
export function useCmsForm(props: CmsFormProps, initial: Record<string, string>) {
    const honeypotField = props.honeypotField || null;
    const form = useForm<Record<string, string>>(honeypotField ? { ...initial, [honeypotField]: "" } : initial);
    const [isSent, setSent] = useState(false);

    function field(name: string): CmsFieldProps {
        return {
            name,
            value: form.data[name] ?? "",
            onChange: (event) => form.setData(name, event.target.value),
        };
    }

    function submit(event?: FormEvent): void {
        event?.preventDefault();
        if (!props.action) {
            return;
        }
        form.post(props.action, {
            preserveScroll: true,
            onSuccess: () => {
                setSent(true);
                form.reset();
            },
        });
    }

    const honeypot: CmsHoneypotProps | null = honeypotField
        ? { ...field(honeypotField), type: "text", tabIndex: -1, autoComplete: "off" }
        : null;

    return {
        data: form.data,
        setData: form.setData,
        errors: form.errors as Record<string, string | undefined>,
        /** The error that is no field's: the block's handler failed. */
        formError: (form.errors as Record<string, string | undefined>).form,
        processing: form.processing,
        isSent,
        field,
        honeypot,
        submit,
    };
}
