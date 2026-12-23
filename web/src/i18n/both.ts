// The tests ask for words of both languages without waiting for them.
import { loadWords } from "./index";
await Promise.all([loadWords("en"), loadWords("ko")]);
