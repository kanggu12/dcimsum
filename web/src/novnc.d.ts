// noVNC has no types of its own: these are the parts of its RFB class that the graphical console
// uses (docs/API.md of noVNC).
declare module "@novnc/novnc" {
  export default class RFB extends EventTarget {
    constructor(target: HTMLElement, urlOrChannel: string | WebSocket, options?: { shared?: boolean; wsProtocols?: string[] });
    scaleViewport: boolean;
    resizeSession: boolean;
    clipViewport: boolean;
    focusOnClick: boolean;
    background: string;
    sendCtrlAltDel(): void;
    // A key by its keysym; code null when the key has no place on a keyboard. Without down, it is
    // pressed and let go.
    sendKey(keysym: number, code: string | null, down?: boolean): void;
    disconnect(): void;
    focus(): void;
    blur(): void;
  }
}
