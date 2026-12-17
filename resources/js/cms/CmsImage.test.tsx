import { render } from "@testing-library/react";
import { expect, it } from "bun:test";
import { CmsImage } from "./CmsImage";

it("draws a media field with its srcset, size and the editor's alt, lazily", () => {
    const { container } = render(
        <CmsImage image={{ src: "/m/1.jpg", srcset: "/m/1-480.jpg 480w", width: 1200, height: 800, alt: "Tyre" }} sizes="50vw" />,
    );
    const img = container.querySelector("img");

    expect(img?.getAttribute("src")).toBe("/m/1.jpg");
    expect(img?.getAttribute("srcset")).toBe("/m/1-480.jpg 480w");
    expect(img?.getAttribute("width")).toBe("1200");
    expect(img?.getAttribute("height")).toBe("800");
    expect(img?.getAttribute("alt")).toBe("Tyre");
    expect(img?.getAttribute("loading")).toBe("lazy");
    expect(img?.getAttribute("sizes")).toBe("50vw");
});

it("draws nothing for an empty media field, and a decorative image with an empty alt", () => {
    expect(render(<CmsImage image={null} />).container.innerHTML).toBe("");
    expect(render(<CmsImage image={{ src: "/m/2.jpg" }} />).container.querySelector("img")?.getAttribute("alt")).toBe("");
});
