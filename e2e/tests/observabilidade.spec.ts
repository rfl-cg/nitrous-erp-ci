import { expect, test } from "@playwright/test";
import { moduloSentry, simularSentry } from "./helpers/sentry";

test("sem DSN, o navegador não baixa o SDK nem envia erros ao Sentry", async ({ browser, baseURL }) => {
  const page = await browser.newPage({ baseURL });
  try {
    const pedidosSentry: string[] = [];
    await page.route(/https?:\/\/[^/]*(?:sentry|ingest)[^/]*\//i, (route) => {
      pedidosSentry.push(route.request().url());
      return route.abort();
    });
    page.on("request", (req) => {
      if (moduloSentry.test(new URL(req.url()).pathname)) pedidosSentry.push(req.url());
    });
    const resposta = page.waitForResponse((res) => new URL(res.url()).pathname === "/v1/publico/observabilidade");
    await page.goto("/login");
    await expect(page.getByRole("button", { name: "Entrar" })).toBeVisible();
    expect(await (await resposta).json()).toMatchObject({ dsn: "" });

    await page.evaluate(() => {
      setTimeout(() => { throw new Error("Erro de teste da observabilidade"); }, 0);
      void Promise.reject(new Error("Rejeição de teste da observabilidade"));
    });
    // Aguarda tanto a importação opcional quanto um eventual envio assíncrono.
    await page.waitForTimeout(750);
    expect(pedidosSentry).toEqual([]);
  } finally {
    await page.close();
  }
});

test("com DSN, envia erro e replay sem dados sensíveis", async ({ browser, baseURL }) => {
  const page = await browser.newPage({ baseURL });
  try {
    await simularSentry(page, baseURL!, 1);
    const sdk = page.waitForResponse((res) => moduloSentry.test(new URL(res.url()).pathname));
    await page.goto("/login?busca=valor-privado");
    await sdk;
    const envelope = "/api/4/envelope/";
    const envio = page.waitForRequest((req) =>
      new URL(req.url()).pathname === envelope && !!req.postData()?.includes('"type":"event"'));
    const replay = page.waitForRequest((req) =>
      new URL(req.url()).pathname === envelope && !!req.postData()?.includes('"type":"replay_recording"'));
    // Repete até o SDK instalar os listeners globais após o download.
    await page.evaluate(() => {
      const texto = document.createElement("p");
      texto.textContent = "texto-privado-replay";
      document.body.append(texto);
      const campo = document.createElement("input");
      campo.value = "campo-privado-replay";
      document.body.append(campo);
      let tentativas = 0;
      const timer = setInterval(() => {
        if (++tentativas >= 10) clearInterval(timer);
        throw new TypeError("Nome de teste, conta@nitrous.test, documento 123.456.789-00");
      }, 100);
    });
    const corpo = (await envio).postData()!;
    expect(corpo).toContain('"type":"TypeError"');
    expect(corpo).toContain('"release":"e2e"');
    // a tela que quebrou vai como o modelo da rota, sem a busca do endereço
    expect(corpo).toContain('"transaction":"/login"');
    expect(corpo).toContain('"stacktrace"');
    expect(corpo).not.toMatch(/Nome de teste|conta@nitrous\.test|123\.456\.789-00|valor-privado/);
    expect((await replay).postData()).not.toMatch(/texto-privado-replay|campo-privado-replay|valor-privado/);
  } finally {
    await page.close();
  }
});

test("falha de rede do navegador não vai ao Sentry; o erro da tela vai", async ({ browser, baseURL }) => {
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
    // O ruído é sempre lançado antes do erro de verdade: se não fosse descartado, sairia primeiro.
    await page.evaluate(() => {
      let tentativas = 0;
      const timer = setInterval(() => {
        if (++tentativas >= 10) clearInterval(timer);
        setTimeout(() => { throw new TypeError("Failed to fetch"); });
        setTimeout(() => { throw new RangeError("erro da tela"); });
      }, 100);
    });
    await expect.poll(() => eventos.some((e) => e.includes('"type":"RangeError"'))).toBe(true);
    expect(eventos.filter((e) => e.includes('"type":"TypeError"'))).toEqual([]);
  } finally {
    await page.close();
  }
});

