// The sound of a critical issue that has just come: two notes, made here, as a file would have to be fetched while the network
// may be what is wrong.
let audio: AudioContext | undefined;

// ready asks for the sound by a press, which a browser wants to have seen before any is heard.
export function ready() {
  try {
    audio ??= new AudioContext();
    void audio.resume();
  } catch {
    // No sound on this machine.
  }
}

export function chime() {
  if (!audio) return;
  if (audio.state === "running") return play(audio);
  // Put to sleep with the screen, say. One that wakes much later has nothing new to tell.
  const [asleep, from] = [audio, Date.now()];
  void asleep.resume().then(() => Date.now() - from < 2000 && play(asleep), () => {});
}

function play(audio: AudioContext) {
  const at = audio.currentTime + 0.02;
  for (const [n, hz] of [880, 659.25, 880, 659.25].entries()) {
    const [tone, loud] = [audio.createOscillator(), audio.createGain()];
    const from = at + n * 0.22 + (n > 1 ? 0.35 : 0);
    tone.type = "sine";
    tone.frequency.value = hz;
    loud.gain.setValueAtTime(0, from);
    loud.gain.linearRampToValueAtTime(0.35, from + 0.015);
    loud.gain.exponentialRampToValueAtTime(0.001, from + 0.5);
    tone.connect(loud).connect(audio.destination);
    tone.start(from);
    tone.stop(from + 0.55);
  }
}
