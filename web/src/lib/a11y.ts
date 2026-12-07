// Keyboard support for elements that act as buttons but aren't <button> (tree rows, list rows, chips): they take
// role="button" and tabIndex={0}, and onKeyDown={keyClick(…)} runs what a click runs.
import type { KeyboardEvent } from "react";

/** onKeyDown for an element that acts as a button: Enter or Space on it — not on a control inside it — runs fn with the element. */
export const keyClick = (fn: (el: HTMLElement) => void) => (e: KeyboardEvent<HTMLElement>) => {
  if (e.target !== e.currentTarget || (e.key !== "Enter" && e.key !== " ")) return;
  e.preventDefault();
  fn(e.currentTarget);
};
