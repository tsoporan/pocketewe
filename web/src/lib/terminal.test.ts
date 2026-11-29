import { expect, test } from "bun:test";
import { screenText } from "./terminal";

test("screenText drops trailing spaces and the blank rows under the text", () => {
  expect(screenText("› 1. Yes   \n  2. No\t\n\n   \n\n")).toBe("› 1. Yes\n  2. No");
});

test("screenText keeps blank lines between text and leading indentation", () => {
  expect(screenText("  a\n\n  b")).toBe("  a\n\n  b");
});

test("screenText of an empty screen is empty", () => {
  expect(screenText("\n \n")).toBe("");
});
