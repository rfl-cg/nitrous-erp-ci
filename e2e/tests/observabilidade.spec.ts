import { expect, test } from "@playwright/test";

const moduloSentry = /\/(?:assets\/sentry-[^/]+\.js|src\/lib\/observabilidade\/sentry\.ts)$/;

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
    const origem = new URL(baseURL!);
    const dsn = `${origem.protocol}//chave@${origem.host}/4`;
    await page.route("**/v1/publico/observabilidade", (route) => route.fulfill({
      json: { dsn, environment: "test", release: "e2e", traces_sample_rate: 0, replays_on_error_sample_rate: 1 },
    }));
    await page.route("**/api/4/envelope/**", (route) => route.fulfill({ body: "{}" }));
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
