// One rule: a hook is asked for on every drawing of a part and in the same order. One that stood after an early return
// took a whole page down where a team was gone, and neither the type check nor a test of the page that is there says so.
import parser from "@typescript-eslint/parser";
import hooks from "eslint-plugin-react-hooks";

export default [
  { ignores: ["dist/**", "src/api/schema.d.ts"] },
  {
    files: ["src/**/*.{ts,tsx}"],
    languageOptions: { parser },
    // The words in the sources that turn off the plugin's other rules say why, for whoever reads them.
    linterOptions: { reportUnusedDisableDirectives: "off" },
    plugins: { "react-hooks": hooks },
    rules: { "react-hooks/rules-of-hooks": "error" },
  },
];
