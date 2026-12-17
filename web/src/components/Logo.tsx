// The mark: a stack of steamer baskets seen from the side, which is also a rack of three units
// with a status light each. The lid's knob gives off one wisp of steam.
export function Logo({ size = 20, steam = true }: { size?: number; steam?: boolean }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true" className="flex-none">
      {steam && size >= 18 && (
        <path d="M12.6 0.8c-1.1 0.9 0.9 1.5-0.2 2.5" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" opacity="0.55" />
      )}
      {/* The lid and its knob. */}
      <path d="M5.2 8.2 7.4 5.6h9.2l2.2 2.6" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" />
      <circle cx="12" cy="4.6" r="1.1" fill="currentColor" />
      {/* The baskets, which are the rack's units. */}
      <rect x="4" y="8.6" width="16" height="12.6" rx="1.4" stroke="currentColor" strokeWidth="1.6" />
      <path d="M4.8 12.8h14.4M4.8 17h14.4" stroke="currentColor" strokeWidth="1.3" />
      {/* One light per unit. */}
      <circle cx="16.6" cy="10.7" r="0.95" fill="currentColor" />
      <circle cx="16.6" cy="14.9" r="0.95" fill="currentColor" />
      <circle cx="16.6" cy="19.1" r="0.95" fill="currentColor" />
    </svg>
  );
}
