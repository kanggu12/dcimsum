import { expect, test } from "vitest";
import { sshCommand } from "./ssh";

test("the command goes as collection does", () => {
  expect(sshCommand({ host: "192.0.2.10", port: 22 }, [])).toBe("ssh 192.0.2.10");
  expect(sshCommand({ host: "192.0.2.10", port: 2222, user: "ops" }, [{ host: "198.51.100.1", port: 22, user: "jump" }, { host: "198.51.100.2", port: 2200 }])).toBe("ssh -J jump@198.51.100.1,198.51.100.2:2200 -p 2222 ops@192.0.2.10");
  expect(sshCommand({ host: "2001:db8::1", port: 22 }, [{ host: "2001:db8::2", port: 2200 }])).toBe("ssh -J [2001:db8::2]:2200 2001:db8::1");
});

test("a name the shell would read is quoted", () => {
  expect(sshCommand({ host: "192.0.2.10", port: 22, user: "a;reboot" }, [])).toBe("ssh 'a;reboot@192.0.2.10'");
  expect(sshCommand({ host: "192.0.2.10", port: 22, user: "o'ps" }, [])).toBe("ssh 'o'\\''ps@192.0.2.10'");
});
