import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// TEMPORÁRIO (CEL-04): despeja as caixas das telas de cadastros no computador e no tablet, para comparar com a base do lote.
const LARGURAS: Record<string, [number, number][]> = {
  desktop: [[1920, 1080], [1366, 768]],
  "tablet-paisagem": [[1180, 820]],
  "tablet-1024": [[1024, 768]],
  "tablet-retrato": [[820, 1180]],
};

test("caixas", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo * 2);
  const larguras = LARGURAS[info.project.name];
  test.skip(!larguras, "celular não entra");
  const email = emailUnico("cel04cx", info);
  await cadastrarEmpresa(page, "Caixas CEL04", email, { nome: "Admin Caixas" });
  test.skip(await ehCelular(page), "celular não entra");
  const { post } = await apiLogada(page.request, email);
  const end = [{ principal: true, logradouro: "Rua das Acácias", numero: "120", bairro: "Centro", cidade: "Vitória", uf: "ES" }];
  const ana = await post("/clientes", { tipo_pessoa: "PF", nome: "Ana Souza Mercearia", documento: "52998224725", celular: "27999991234", limite_credito: "1000.00", enderecos: end });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Bruno Atacado com um nome muito comprido para conferir o corte", documento: "12345678909" });
  const forn = await post("/fornecedores", { tipo_pessoa: "PF", nome: "Distribuidora Norte", documento: "52998224725" });
  await post("/transportadoras", { tipo_pessoa: "PF", nome: "Rápido Sul", documento: "12345678909" });
  const telas = [
    ["clientes", "/cadastros/clientes"],
    ["ficha", `/cadastros/clientes/${ana.id}`],
    ["novo", "/cadastros/clientes/novo"],
    ["editar", `/cadastros/clientes/${ana.id}/editar`],
    ["fornecedores", "/cadastros/fornecedores"],
    ["fornecedor", `/cadastros/fornecedores/${forn.id}`],
    ["transportadoras", "/cadastros/transportadoras"],
  ];
  for (const [w, h] of larguras) {
    await page.setViewportSize({ width: w, height: h });
    for (const [nome, url] of telas) {
      await page.goto(url);
      await expect(page.locator("main, [data-testid]").first()).toBeVisible();
      await semEsqueleto(page);
      await page.evaluate(() => document.fonts.ready);
      // a tela está pronta quando dois retratos seguidos, com 2 s entre eles, saem iguais
      const retrato = () =>
        page.evaluate(() =>
          [...document.querySelectorAll<HTMLElement>("body *")]
            .filter((el) => el.getClientRects().length && !el.closest("svg svg, [role=status]"))
            .map((el) => {
              const r = el.getBoundingClientRect();
              const cls = typeof el.className === "string" ? el.className.trim().replace(/\s+/g, ".") : "";
              return `${el.tagName.toLowerCase()}.${cls}|${Math.round(r.x)}|${Math.round(r.y)}|${Math.round(r.width)}|${Math.round(r.height)}`;
            }),
        );
      let linhas: string[] = [];
      await expect
        .poll(
          async () => {
            await assentar(page);
            const agora = await retrato();
            const igual = agora.join() === linhas.join();
            linhas = agora;
            return igual;
          },
          { intervals: [2000], timeout: 60_000 },
        )
        .toBe(true);
      console.log(linhas.map((l, i) => `CX|${w}|${nome}|${i}|${l}`).join("\n"));
    }
  }
});
