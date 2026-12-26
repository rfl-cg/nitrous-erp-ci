import { expect, test } from "@playwright/test";
import { moduloSentry, simularSentry } from "./helpers/sentry";

// Sonda da revisão: rede recusada, pedaço que sumiu e objeto rejeitado, um de cada vez, no SDK de verdade.
test("rev62a: rejeições sem quadro nosso, uma de cada vez", async ({ browser, baseURL }) => {
  const page = await browser.newPage({ baseURL });
  try {
    await simularSentry(page, baseURL!);
    const eventos: string[] = [];
    page.on("request", (req) => {
      const corpo = new URL(req.url()).pathname === "/api/4/envelope/" ? req.postData() : null;
      if (corpo?.includes('"type":"event"')) eventos.push(corpo);
    });
    const sdk = page.waitForResponse((res) => moduloSentry.test(new URL(res.url()).pathname));
    await page.goto("/login");
    await sdk;
    const resumo = () => eventos.filter((e) => !/"lineno":[12]\d\d,/.test(e)).map((e) => /"exception":\{.{0,160}/.exec(e)?.[0] ?? e.slice(0, 160));
    const marcar = async (linha: number) => {
      await expect.poll(async () => {
        await page.evaluate((l) => {
          const e = new RangeError("marca");
          e.stack = `RangeError: marca\n    at s (${location.origin}/assets/a.js:${l}:1)`;
          setTimeout(() => { throw e; }, 4000);
        }, linha);
        return eventos.some((e) => e.includes(`"lineno":${linha},`));
      }, { timeout: 30000, intervals: [5000] }).toBe(true);
    };
    await marcar(100);
    console.log("REV62B antes:", JSON.stringify(resumo()));

    await page.evaluate(() => { setTimeout(() => { void fetch("http://127.0.0.1:9/nada"); }, 0); });
    await marcar(201);
    console.log("REV62B rede recusada:", JSON.stringify(resumo()));
    const depoisDaRede = resumo().length;

    await page.evaluate(() => { setTimeout(() => { void import(/* @vite-ignore */ `${location.origin}/assets/nao-existe-rev62a.js`); }, 0); });
    await marcar(202);
    console.log("REV62B pedaco sumido:", JSON.stringify(resumo()));
    const depoisDoImport = resumo().length;

    await page.evaluate(() => { setTimeout(() => { void Promise.reject({ motivo: "objeto solto" }); }, 0); });
    await marcar(203);
    console.log("REV62B objeto rejeitado:", JSON.stringify(resumo()));

    expect.soft(depoisDaRede).toBe(0);
    expect.soft(depoisDoImport).toBe(1);
    expect.soft(resumo().length).toBe(2);
  } finally {
    await page.close();
  }
});
