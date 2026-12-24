import { expect, test } from "vitest";
import { translate } from "../i18n";
import { saidOf } from "./auditsaid";

const ko = (key: string, values?: Record<string, string | number>) => translate("ko", key, values);

test("what an entry is of is said in the page's language", () => {
  expect(saidOf(ko, "device", "1 devices: cn010")).toBe("장비 1대: cn010");
  expect(saidOf(ko, "device", "7 devices: a, b, c, d, e and 2 more")).toBe("장비 7대: a, b, c, d, e 외 2개");
  expect(saidOf(ko, "cable", "2 cables: a:1 - b:1, a:2 - b:2")).toBe("케이블 2개: a:1 - b:1, a:2 - b:2");
  expect(saidOf(ko, "custom_field", "3 custom fields: Team, Rent, Until")).toBe("사용자 정의 항목 3개: Team, Rent, Until");
  expect(saidOf(ko, "rack_check", "A01: 2 missing, 0 different, 1 not on record; partial, 3 not checked")).toBe("A01: 없음 2, 미등록 1, 확인하지 않은 장비 3대");
  expect(saidOf(ko, "rack_check", "A01: all as recorded")).toBe("A01: 모두 등록값과 같음");
  expect(saidOf(ko, "rack_check", "A01: nothing found; partial, 1 not checked")).toBe("A01: 다른 점 없음, 확인하지 않은 장비 1대");
  expect(saidOf(ko, "rack_check", "A01: cn01 as recorded")).toBe("A01: cn01 등록값과 같음");
});

test("a name is left as it is", () => {
  for (const name of ["cn01", "12 devices", "A01: missing", "rack: one"]) expect(saidOf(ko, "device", name)).toBe(name);
});
