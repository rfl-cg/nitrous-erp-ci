// UX-32: consulta fora de `pages/` que falha não some nem mente. A caixa de alçada (ui/AprovacaoCaixa), o grupo econômico (shell) e o
// quadro de implantação do Painel (painel) e o uso da IA no painel do Assistente (assistente-ia) avisam «Não foi possível…» com «Tentar de novo» (o `ErroCarregar` compacto das listas),
// em vez de sumir (alçada, implantação) ou cair em «Você tem uma empresa» (grupo). Depois do «Tentar de novo» a tela de verdade volta.
// Computador e todos os perfis de toque (a regra vem de `perfil(info)`: toque e largura, nunca o nome do perfil), claro e escuro.
import { expect, test, type Locator, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { falharLista } from "./helpers/falhar-rota";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { aplicarTema, conferirAlturaDeToque, semRolagemLateral, verificaNaTela } from "./helpers/layout";
import { abrirGrupoEconomico } from "./helpers/navegacao";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

/** O aviso compacto está inteiro na tela, nos dois temas, com «Tentar de novo» de 44 px no toque e sem rolagem lateral. */
async function conferirAviso(page: Page, aviso: Locator, nome: string, toque: boolean) {
  await aviso.first().scrollIntoViewIfNeeded();
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await verificaNaTela(aviso, `${nome} (${tema})`);
    await semRolagemLateral(page, { mensagem: `${nome}: rolagem lateral (${tema})`, referencia: "dispositivo", repetir: true });
  }
  await aplicarTema(page, "light");
  const tentar = aviso.first().getByRole("button", { name: "Tentar novamente" });
  if (toque) conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0, `${nome}: «Tentar novamente» com 44 px`);
  return tentar;
}

test("consultas da casca que falham: alçada, grupo econômico e implantação avisam e recarregam", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque } = perfil(info);
  const email = `uxerrocasca.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Erro Casca", email);

  // preparo pela API: uma conta a pagar acima de uma alçada de pagamento (a caixa de aprovação aparece)
  const api = await apiLogada(page.request, email, { verificarGet: true });
  const conta = (await api.post("/financeiro/contas-a-pagar", {
    descricao: "Aluguel erro casca",
    competencia: "2027-01-01",
    vencimento: "2027-02-10",
    valor: "1.000,00",
    plano_conta_id: await planoDeContas(api, "despesa"),
    forma_pagamento_id: await formaDePagamento(api, "boleto"),
    conta_bancaria_id: await contaBancaria(api),
  })).id as string;
  await api.put("/config/alcada", { versao: "0001-01-01T00:00:00Z", tipo: "pagamento", limite: "500,00", ativo: true });

  await test.step("alçada: a caixa não some quando a consulta falha, e volta com «Tentar de novo»", async () => {
    const f = await falharLista(page, /\/v1\/aprovacoes\/situacao(\?|$)/, 1);
    await page.goto(`/financeiro/contas-a-pagar/${conta}`);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Aluguel erro casca");
    const aviso = page.getByRole("alert").filter({ hasText: "Não foi possível conferir a alçada" });
    await expect(aviso).toBeVisible();
    // nenhuma caixa de aprovação (a pessoa não pode achar que não precisa de aprovação) e nenhum botão trava por causa do aviso
    await expect(page.getByTestId("aprovacao-caixa")).toHaveCount(0);
    const tentar = await conferirAviso(page, aviso, "erro da alçada", toque);
    await tentar.click();
    await expect(page.getByTestId("aprovacao-caixa")).toBeVisible();
    await expect(page.getByTestId("aprovacao-badge")).toContainText("Precisa de aprovação");
    await expect(aviso).toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  await test.step("grupo econômico: a falha não vira «Você tem uma empresa»; os grupos de acesso avisam na faixa do campo", async () => {
    const fVisao = await falharLista(page, /\/v1\/grupo-economico(\?|$)/, 1);
    const fGrupos = await falharLista(page, /\/v1\/grupos-acesso(\?|$)/, 1);
    await page.goto("/");
    await abrirGrupoEconomico(page, toque); // computador: menu da conta; toque: gaveta (o menu da conta fica escondido no toque)
    const modal = page.getByTestId("grupo-economico");
    await expect(modal).toBeVisible();
    const aviso = modal.getByRole("alert").filter({ hasText: "Não foi possível carregar o grupo econômico" });
    await expect(aviso).toBeVisible();
    await expect(modal.getByText("Você tem uma empresa")).toHaveCount(0);
    const faixas = modal.getByTestId("erro-opcoes");
    await expect(faixas).toHaveCount(2);
    await expect(faixas.first()).toContainText("Não foi possível carregar os grupos de acesso");
    await conferirAviso(page, faixas, "faixa dos grupos de acesso", toque);
    const tentar = await conferirAviso(page, aviso, "erro do grupo econômico", toque);
    await tentar.click();
    await expect(modal.getByText("Você tem uma empresa")).toBeVisible();
    await expect(aviso).toHaveCount(0);
    await faixas.first().getByRole("button", { name: "Tentar novamente" }).click();
    await expect(faixas).toHaveCount(0);
    expect(fVisao.falhas()).toBe(1);
    expect(fGrupos.falhas()).toBe(1);
    await fVisao.parar();
    await fGrupos.parar();

    // O primeiro vínculo só nasce ao formar o grupo. Confira também a lista depois da criação.
    await modal.getByTestId("grupo-nova-empresa").fill("Segunda Casca");
    await modal.getByRole("button", { name: "Criar empresa", exact: true }).click();
    await expect(modal.getByText("Segunda Casca", { exact: true })).toBeVisible();
    await expect(modal.getByText(/\(atual\)/)).toBeVisible();
    await expect(modal.getByText("Você tem uma empresa")).toHaveCount(0);
  });

  await test.step("implantação: o quadro não some do Painel quando a consulta falha, e volta com «Tentar de novo»", async () => {
    const f = await falharLista(page, /\/v1\/painel\/implantacao(\?|$)/, 1);
    await page.goto("/");
    const aviso = page.getByRole("alert").filter({ hasText: "Não foi possível carregar a implantação" });
    await expect(aviso).toBeVisible();
    await expect(page.getByTestId("pn-implantacao")).toHaveCount(0);
    const tentar = await conferirAviso(page, aviso, "erro da implantação", toque);
    await tentar.click();
    await expect(page.getByTestId("pn-implantacao")).toBeVisible();
    await expect(aviso).toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  await test.step("assistente: o painel avisa que não conseguiu conferir a IA, em vez de seguir como se tudo estivesse certo", async () => {
    // o botão do topo e o painel usam a mesma consulta (`ia-uso`): falha em todas as chamadas até o «Tentar de novo»
    const f = await falharLista(page, /\/v1\/ia\/uso(\?|$)/, 99);
    await page.goto("/");
    await page.getByTestId("assistente-ia").click();
    const painel = page.getByTestId("painel-ia");
    await expect(painel).toBeVisible();
    const aviso = painel.getByRole("alert").filter({ hasText: "Não foi possível conferir o Assistente." });
    await expect(aviso).toBeVisible();
    await expect(painel.getByLabel("Gasto de IA hoje")).toHaveCount(0);
    const tentar = await conferirAviso(page, aviso, "erro do Assistente", toque);
    await f.parar();
    await tentar.click();
    await expect(painel.getByLabel("Gasto de IA hoje")).toContainText("IA hoje");
    await expect(aviso).toHaveCount(0);
    expect(f.falhas()).toBeGreaterThanOrEqual(1);
  });
});
