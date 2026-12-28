import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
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
    for (const [nome, rota] of LISTAS) {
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
