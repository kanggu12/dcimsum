// Where dcimsum itself is on the web. The pages work without any of it: these are links alone.
export const REPO = "https://github.com/kanggu12/dcimsum";
export const project = {
  repo: REPO,
  docs: `${REPO}/tree/main/docs#readme`,
  license: `${REPO}/blob/main/LICENSE`,
  bug: `${REPO}/issues/new/choose`,
  // The form for a device that is read wrong, which the file of its answer is attached to.
  report: `${REPO}/issues/new?template=device_report.yml`,
  install: `${REPO}#quick-start`,
  // What is new in the version that runs, or in all of them for one that was built from the source.
  notes: (version: string) => (/^v\d+\.\d+\.\d+$/.test(version) ? `${REPO}/releases/tag/${version}` : `${REPO}/releases`),
};
