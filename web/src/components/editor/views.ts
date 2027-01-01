// The blocks that are more than their words: an item with a box to tick, a box with its sign, and a picture.
import type { Node as Doc } from "prosemirror-model";
import type { EditorView, NodeView } from "prosemirror-view";
import { at } from "../../lib/base";
import { mostWide, pictureOf } from "../../lib/markdown";

const make = (tag: string, className?: string): HTMLElement => {
  const el = document.createElement(tag);
  if (className) el.className = className;
  return el;
};

// A list item. One with a box has it where the sign of the others stands, and a press on it ticks it.
export class ItemView implements NodeView {
  dom: HTMLElement;
  contentDOM: HTMLElement;
  box: HTMLInputElement | null = null;

  // tick is what the box of an item that says nothing yet is called.
  constructor(
    node: Doc,
    view: EditorView,
    pos: () => number | undefined,
    private tick: string,
  ) {
    this.dom = make("li");
    this.contentDOM = this.dom;
    if (node.attrs.checked === null) return;
    const box = (this.box = make("input", "check") as HTMLInputElement);
    box.type = "checkbox";
    box.tabIndex = -1;
    box.contentEditable = "false";
    // The words keep the keyboard.
    box.addEventListener("mousedown", (e) => e.preventDefault());
    box.addEventListener("click", (e) => {
      // The box shows what the text says, once it says so.
      e.preventDefault();
      const p = pos();
      if (p === undefined || !view.editable) return;
      const now = view.state.doc.nodeAt(p);
      if (now) view.dispatch(view.state.tr.setNodeMarkup(p, undefined, { checked: !now.attrs.checked }));
    });
    this.contentDOM = make("div", "prose-item");
    this.dom.append(box, this.contentDOM);
    this.show(node);
  }

  private show(node: Doc) {
    this.dom.dataset.checked = String(node.attrs.checked);
    // After the press that led here, which would set it back.
    const box = this.box!;
    box.setAttribute("aria-label", node.firstChild?.textContent.trim() || this.tick);
    box.checked = node.attrs.checked as boolean;
    window.setTimeout(() => (box.checked = this.dom.dataset.checked === "true"));
  }

  update(node: Doc): boolean {
    if (node.type.name !== "item" || (node.attrs.checked === null) !== !this.box) return false;
    if (this.box) this.show(node);
    return true;
  }

  ignoreMutation(m: { type: string; target: Node }): boolean {
    return m.type !== "selection" && !this.contentDOM.contains(m.target);
  }
}

// A picture, with what it is called under it.
export class PictureView implements NodeView {
  dom: HTMLElement;
  private img: HTMLImageElement;
  private words: HTMLElement;

  constructor(private node: Doc) {
    this.dom = make("figure", "prose-picture");
    this.img = make("img") as HTMLImageElement;
    this.img.draggable = false;
    this.words = make("figcaption");
    this.dom.append(this.img, this.words);
    this.show();
  }

  private show() {
    const { src, alt, width } = this.node.attrs as { src: string; alt: string; width: number | null };
    const of = pictureOf(src);
    const file = at(`/api/v1${src}`);
    if (this.img.getAttribute("src") !== file) this.img.src = file;
    if (of) {
      this.img.width = of.w;
      this.img.height = of.h;
      this.dom.style.maxWidth = `${mostWide(of)}px`;
    }
    this.img.alt = alt;
    this.dom.style.width = `${width ?? 100}%`;
    this.words.textContent = alt;
    this.words.hidden = !alt;
  }

  update(node: Doc): boolean {
    if (node.type !== this.node.type) return false;
    this.node = node;
    this.show();
    return true;
  }

  selectNode() {
    this.dom.classList.add("ProseMirror-selectednode");
  }
  deselectNode() {
    this.dom.classList.remove("ProseMirror-selectednode");
  }
  ignoreMutation(): boolean {
    return true;
  }
}
