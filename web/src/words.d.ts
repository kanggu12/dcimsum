// Made of i18n/areas by words() in vite.config.ts.
declare module "virtual:words/*" {
  const words: Record<string, string>;
  export default words;
}
