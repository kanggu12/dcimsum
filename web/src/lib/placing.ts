// The way to the page that finds places for devices (pages/Space.tsx), with some that stand in no rack yet: each into the
// racks that have room for it.

// MOST is how many devices that page takes in one go.
export const MOST = 100;

export const placing = (ids: readonly number[]) => `/racks/find?device=${ids.slice(0, MOST).join(",")}&into=racks`;
