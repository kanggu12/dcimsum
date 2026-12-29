// The first run in a Korean browser: what each step says about a value the server refuses, and
// an installation name left empty as its placeholder suggests.
import { login, sleep } from "./lib.mjs";

// No setup through the API: the first run is what is tested.
export const fresh = true;

export default async function (t) {
  const { page } = await t.open(null, `/setup?code=${t.server.setupCode()}`, { ctx: { locale: "ko-KR", timezoneId: "Asia/Seoul" } });
  const form = page.locator("form");
  await page.getByLabel("설정 코드").waitFor();
  await page.getByLabel("비밀번호", { exact: true }).fill(t.password);
  await page.getByLabel("비밀번호 확인").fill(t.password);
  // Words of the server's checks are English and name its rules; the page says it in its own.
  const english = async () => /expected|pattern|length/i.test(await form.innerText());

  await t.step("user name", async () => {
    await page.getByLabel("사용자 이름").fill("관리자");
    await page.getByRole("button", { name: "관리자 만들기" }).click();
    await sleep(800);
    const under = await page.getByLabel("사용자 이름").locator("xpath=following-sibling::div[contains(@class,'error-text')]").innerText().catch(() => "");
    await t.check("first run: a user name with other letters is said in Korean under the field", under !== "" && !(await english()), `"${under}"`);
  });

  await t.step("display name", async () => {
    await page.getByLabel("사용자 이름").fill("admin");
    await page.locator("input[autocomplete=name]").fill("가".repeat(101));
    await page.getByRole("button", { name: "관리자 만들기" }).click();
    await sleep(800);
    const under = await page.locator("input[autocomplete=name]").locator("xpath=following-sibling::div[contains(@class,'error-text')]").innerText().catch(() => "");
    await t.check("first run: a display name over 100 characters is said under the field", under !== "" && !(await english()), `"${under}"`);
    await page.locator("input[autocomplete=name]").fill("관리자");
    await page.getByRole("button", { name: "관리자 만들기" }).click();
  });

  await t.step("the rest of the first run", async () => {
    await page.getByLabel("이 dcimsum의 이름").waitFor();
    const placeholder = await page.getByLabel("이 dcimsum의 이름").getAttribute("placeholder");
    await page.getByRole("button", { name: "다음" }).click();
    // The next step is the choice of how to start, an empty installation first.
    const on = await page
      .getByRole("radio", { name: /서버룸 새로 그리기/ })
      .waitFor({ timeout: 3000 })
      .then(() => true)
      .catch(() => false);
    const info = await (await fetch(t.base + "/api/v1/info")).json();
    await t.check("first run: an empty installation name takes the name its field shows", on && info.name === placeholder, `went on=${on}, name "${info.name}", placeholder "${placeholder}"`);
    if (!on) return;
    // The room, and its power with it, the accounts and the devices may all be passed over; the last step says so, and opens the app.
    await page.getByRole("button", { name: "다음" }).click();
    await page.getByLabel("열당 랙 수").waitFor();
    await page.getByRole("button", { name: "건너뛰기" }).click();
    await page.getByLabel("비밀번호", { exact: true }).first().waitFor();
    await page.getByRole("button", { name: "건너뛰기" }).click();
    await page.getByLabel("검색 대상").waitFor();
    await page.getByRole("button", { name: "건너뛰기" }).click();
    await page.getByRole("button", { name: "dcimsum 열기" }).waitFor();
    const unset = await page.getByText("설정 안 함").count();
    await t.check("first run: what was passed over is said at the end", unset === 4, `${unset} lines`);
    await page.getByRole("button", { name: "dcimsum 열기" }).click();
    await page.locator("main h1").first().waitFor();
    // The admin made here signs in over the API too.
    await login(t.base, "admin");
  });
}
