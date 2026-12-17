import type { ImgHTMLAttributes } from "react";

/** A media field as the cms resolves it (cms.MediaImage): the original, its srcset and size, the editor's alt. */
export type MediaImage = {
    src: string;
    srcset?: string | null;
    width?: number | null;
    height?: number | null;
    alt?: string | null;
};

type CmsImageProps = Omit<ImgHTMLAttributes<HTMLImageElement>, "src" | "srcSet"> & {
    /** The resolved media field; null or undefined draws nothing. */
    image: MediaImage | null | undefined;
};

/**
 * An <img> of a resolved media field: its srcset, width and height (no layout shift) and the editor's alt, lazy by
 * default. Pass `sizes` with the srcset, and `alt` to override the editor's; `loading="eager"` for the first screen.
 */
export function CmsImage({ image, alt, loading = "lazy", decoding = "async", ...rest }: CmsImageProps) {
    if (!image?.src) {
        return null;
    }

    return (
        <img
            src={image.src}
            srcSet={image.srcset ?? undefined}
            width={image.width ?? undefined}
            height={image.height ?? undefined}
            alt={alt ?? image.alt ?? ""}
            loading={loading}
            decoding={decoding}
            {...rest}
        />
    );
}
