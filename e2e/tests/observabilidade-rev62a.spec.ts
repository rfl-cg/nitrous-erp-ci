import { expect, test } from "@playwright/test";
import { moduloSentry, simularSentry } from "./helpers/sentry";

// Sonda da revisão: o que o filtro de ruído descarta, medido no SDK de verdade.
test("rev62a: o filtro de ruído não descarta erro de verdade", async ({ browser, baseURL }) => {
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
    await page.evaluate(() => {
      let n = 0;
      const t = setInterval(() => {
        if (++n >= 10) clearInterval(t);
        const e = new RangeError("sentinela");
        e.stack = `RangeError: sentinela\n    at s (${location.origin}/assets/a.js:100:1)`;
        setTimeout(() => { throw e; });
      }, 150);
    });
    await expect.poll(() => eventos.some((e) => e.includes('"lineno":100,'))).toBe(true);

    await page.evaluate(() => {
      const nosso = (linha: number) => `    at f (${location.origin}/assets/a.js:${linha}:1)`;
      const ext = (linha: number) => `    at g (chrome-extension://abcdef/c.js:${linha}:1)`;
      const lancar = (e: Error, ...quadros: string[]) => {
        e.stack = `${e.name}: ${e.message}\n${quadros.join("\n")}`;
        setTimeout(() => { throw e; });
      };
      const nome = (n: string, m: string) => Object.assign(new Error(m), { name: n });
      // real do navegador: rede recusada (ruído) e pedaço que sumiu depois de publicar (erro)
      void fetch("http://127.0.0.1:9/nada");
      void import(/* @vite-ignore */ `${location.origin}/assets/nao-existe-rev62a.js`);
      lancar(new TypeError("x is undefined"), nosso(101), ext(9));          // extensão só chamou o nosso
      lancar(new TypeError("y is undefined"), ext(102), nosso(103));        // nasceu na extensão (ruído)
      lancar(nome("ApiError", "Erro interno"), nosso(104));                 // 500 da API
      lancar(nome("AbortError", "The operation was aborted."), nosso(105)); // cancelamento
      const causaRede = new TypeError("Failed to fetch"); causaRede.stack = `TypeError: Failed to fetch\n${nosso(1061)}`;
      lancar(new RangeError("não foi possível salvar", { cause: causaRede }), nosso(106));
      const causaNossa = new RangeError("por dentro"); causaNossa.stack = `RangeError: por dentro\n${nosso(1071)}`;
      lancar(new TypeError("Failed to fetch", { cause: causaNossa }), nosso(107)); // rede (ruído)
      lancar(new Error(""), nosso(108));                                    // sem mensagem
      lancar(new TypeError("Failed to fetch dynamically imported module: " + location.origin + "/assets/t.js"), nosso(109));
      lancar(new TypeError("Failed to execute 'fetch' on 'Window': Invalid value"), nosso(110));
      lancar(nome("ChunkLoadError", "Loading chunk 3 failed."), nosso(111));
      void Promise.reject({ motivo: "objeto solto" });
      // fecha a leva: sai depois que os de cima (inclusive os do navegador) já tiveram tempo de sair
      setTimeout(() => lancar(new RangeError("fim"), nosso(199)), 6000);
    });
    await expect.poll(() => eventos.some((e) => e.includes('"lineno":199,')), { timeout: 20000 }).toBe(true);
    const tudo = eventos.join("\n");
    const linhas = [101, 102, 103, 104, 105, 106, 107, 108, 109, 110, 111].filter((l) => tudo.includes(`"lineno":${l},`));
    const tipos = eventos.map((e) => [...e.matchAll(/"type":"(\w*Error)"/g)].map((m) => m[1]).join(">") + "|" + (/"lineno":(\d+),/.exec(e)?.[1] ?? "-"));
    console.log("REV62A linhas enviadas:", JSON.stringify(linhas));
    console.log("REV62A eventos:", JSON.stringify(tipos));
    expect(linhas).toEqual([101, 104, 105, 106, 108, 109, 110, 111]);
    // sem quadro nosso: o import() que falhou de verdade e o objeto rejeitado; a rede recusada não conta
    const semMarca = eventos.filter((e) => !/"lineno":1\d\d,/.test(e) && !e.includes("sentinela"));
    console.log("REV62A sem marca:", semMarca.length, JSON.stringify(semMarca.map((e) => (/"exception":\{.{0,200}/.exec(e)?.[0] ?? e.slice(0, 200)))));
    expect(semMarca.length).toBe(2);
  } finally {
    await page.close();
  }
});
