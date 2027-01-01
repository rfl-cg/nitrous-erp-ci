import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// FIN-12: o vencimento que cai em fim de semana ou feriado, por condição de pagamento (manter, próximo dia útil, dia útil anterior).
// Roda no computador e nos perfis de toque (mobile-*.spec.ts).


test("condição de pagamento: ajuste do vencimento em fim de semana ou feriado", async ({ page, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const touch = isMobile;
  const minimo = touch ? 44 : 0;
  const email = emailUnico("diautil", info);
  await cadastrarEmpresa(page, "Dia Util E2E", email, { nome: "Admin Dia Util" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };

  await page.goto("/configuracoes/condicoes-pagamento");
  await page.getByRole("link", { name: "Criar condição" }).click();
  await expect(page.getByTestId("condicao-editar")).toBeVisible();
  await page.getByTestId("condicao-nome").fill("Sete dias em dia útil");
  const campo = page.getByTestId("ajuste-vencimento");
  await expect(campo).toHaveValue("manter");
  // 7 dias de 14/11 caem no sábado 21/11; o dia útil anterior nunca fica antes da emissão (à vista no sábado iria para a frente)
  await page.getByLabel("Dias da parcela 1").fill("7");
  await page.getByLabel("Emissão da simulação").fill("2026-11-14");
  await expect(page.getByTestId("simulacao-parcela")).toHaveCount(1);
  await expect(page.getByTestId("simulacao-movido")).toHaveCount(0); // «manter»: igual a antes
  await campo.selectOption("proximo_dia_util");
  await expect(page.getByTestId("simulacao-parcela")).toContainText("23/11/2026");
  await expect(page.getByTestId("simulacao-movido")).toContainText("movido de 21/11 (sábado)");
  await campo.selectOption("dia_util_anterior");
  await expect(page.getByTestId("simulacao-parcela")).toContainText("19/11/2026"); // 20/11 é feriado nacional
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await campo.selectOption("proximo_dia_util");
  await page.getByTestId("salvar-condicao").click();
  await expect(page.getByText(/Condição "Sete dias em dia útil" salva\./)).toBeVisible();

  const lista = await (await page.request.get("/v1/financeiro/condicoes-pagamento", { headers })).json();
  expect(lista[0].ajuste_vencimento).toBe("proximo_dia_util");
  const sim = await (await page.request.post("/v1/financeiro/condicoes-pagamento/simulacao", { headers, data: { condicao_id: lista[0].id, valor: "100,00", emissao: "2026-11-14" } })).json();
  expect(sim.parcelas[0].vencimento).toBe("2026-11-23");
  expect(sim.parcelas[0].movido_de).toBe("2026-11-21");
});
