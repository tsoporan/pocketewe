import { describe, expect, test } from "bun:test";
import { imageText, withImages } from "./images";

const a = "/home/dev/.local/state/herdr-pocket/uploads/k3x7q2mw7tabcdef.png";
const b = "/home/dev/.local/state/herdr-pocket/uploads/zz2345abcdefghij.jpg";

describe("withImages", () => {
  test("puts the paths after the text", () => {
    expect(withImages(" Why is this off?\n", [a, b])).toBe(`Why is this off? ${a} ${b}`);
  });
  test("images alone", () => {
    expect(withImages("  ", [a])).toBe(a);
  });
  test("no images", () => {
    expect(withImages("hi", [])).toBe("hi");
  });
});

describe("imageText", () => {
  test("shows each uploaded image as [image]", () => {
    expect(imageText(`Why is this off? ${a} ${b}`)).toBe("Why is this off? [image] [image]");
  });
  test("leaves other paths alone", () => {
    const other = "Look at /home/dev/src/uploads/notes.png and /tmp/uploads/k3x7q2mw7tabcdef.gif";
    expect(imageText(other)).toBe(other);
  });
});
