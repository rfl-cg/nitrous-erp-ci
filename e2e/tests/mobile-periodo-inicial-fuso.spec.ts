import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// ROB-152 — o período inicial das listas parte do dia de Brasília, o mesmo do atalho «Este mês». Aparelho em Auckland
// (UTC+13) na virada do mês: 30/11 09:00 em Brasília, já 01/12 em Auckland. Relógio fixo e fuso do aparelho explícito
// (sem a data de hoje: QUAL-58).

const LISTAS: [string, string][] = [
  ["Ajustes de estoque", "/estoque/ajustes"],
  ["Vendas", "/vendas"],
  ["Contas a pagar", "/financeiro/contas-a-pagar"],
  ["NF-e", "/fiscal/nfe"],
];

test("ROB-152 a lista abre no mês de Brasília com o aparelho em outro fuso, igual ao atalho «Este mês»", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const ctx = await contextoDoPerfil(browser, info, { desktop: true, timezoneId: "Pacific/Auckland" });
  const page = await ctx.newPage();
  try {
    await cadastrarEmpresa(page, "Periodo Fuso", emailUnico("rob152", info), { nome: "Admin ROB152" });
    await page.clock.setFixedTime("2026-11-30T12:00:00Z");
    const celular = perfil(info).celular;
    for (const [nome, rota] of LISTAS) {
      // as listas que têm vista própria no celular: o período é o subtítulo do topo, que abre a folha de filtros
      if (celular && (rota === "/vendas" || rota === "/estoque/ajustes" || rota === "/fiscal/nfe")) {
        const caminho = rota === "/estoque/ajustes" ? "/v1/ajustes-estoque" : `/v1${rota}`;
        const pedido = page.waitForRequest((r) => r.method() === "GET" && new URL(r.url()).pathname === caminho && new URL(r.url()).searchParams.has("de"));
        await page.goto(rota);
        const inicial = new URL((await pedido).url()).searchParams;
        expect(inicial.get("de"), `${nome}: início do mês de Brasília`).toBe("2026-11-01");
        expect(inicial.get("ate"), `${nome}: fim do mês de Brasília`).toBe("2026-11-30");
        const subtitulo = page.locator(".cel-topo-sub");
        await expect(subtitulo, nome).toContainText("Novembro de 2026");
        await subtitulo.click();
        const grupoPeriodo = page.getByRole("group", { name: "Período" });
        const esteMes = grupoPeriodo.getByRole("button", { name: "Este mês", exact: true });
        await expect(esteMes, `${nome}: atalho «Este mês» já marcado`).toHaveAttribute("aria-pressed", "true");
        await grupoPeriodo.getByRole("button", { name: "Hoje", exact: true }).click();
        await esteMes.click();
        await grupoPeriodo.getByRole("button", { name: "Personalizado", exact: true }).click();
        await expect(page.getByLabel("De", { exact: true }), `${nome}: De de «Este mês»`).toHaveValue("2026-11-01");
        await expect(page.getByLabel("Até", { exact: true }), `${nome}: Até de «Este mês»`).toHaveValue("2026-11-30");
        await esteMes.click();
        await page.getByRole("button", { name: /^(Exibir |Aplicar filtros)/ }).click();
        await expect(subtitulo, `${nome}: «Este mês» concorda com o período inicial`).toContainText("Novembro de 2026");
        continue;
      }
      await page.goto(rota);
      const botao = page.getByTestId("periodo");
      await expect(botao, nome).toContainText("Novembro de 2026");
      await botao.click();
      await page.getByRole("button", { name: "Este mês", exact: true }).click();
      await expect(botao, `${nome}: «Este mês» concorda com o período inicial`).toContainText("Novembro de 2026");
    }
  } finally {
    await ctx.close();
  }
});
