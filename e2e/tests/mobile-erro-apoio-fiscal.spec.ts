// UX-51: as consultas de apoio do fiscal (naturezas, configuração da loja, formas de pagamento, grupos de tributação, lojas, configuração
// da NFS-e) que falham avisam; não deixam o campo vazio como se não houvesse cadastro. Na NF-e é UMA faixa para o conjunto, antes dos
// botões de emitir (que não mudam); na NFS-e a faixa também vem no alto; e a tela de configuração da NFS-e, que É a consulta, mostra o
// erro com «Tentar de novo» em vez de girar sem fim. Só avisa: nenhuma regra fiscal é decidida aqui. Computador e perfis de toque.
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { conferirErroDeLista, type CasoDeErro } from "./helpers/erro-lista";
import { falharLista } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaLayout, verificaNaTela } from "./helpers/layout";
import { configFiscal } from "./helpers/nfse";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// Só a chamada da loja (`loja_id=`): ao abrir a tela direto, o formulário ainda não sabe a loja e pede a mesma lista sem ela, uma vez, antes
// do «quem sou eu» chegar (no build de produção chega sempre). Essa chamada sem loja é descartada quando a loja chega; se ela gastasse a
// única falha, o aviso nunca apareceria. A chamada com a loja é a que a tela mostra, e é uma só em qualquer ritmo.
const NATUREZAS = /\/v1\/fiscal\/naturezas\?(.*&)?loja_id=/;
const CONFIG_FISCAL = /\/v1\/fiscal\/config\?loja_id=/;
const CONFIG_NFSE = /\/v1\/fiscal\/nfse\/config\?loja_id=/;
const LOJAS = /\/v1\/lojas(\?|$)/;

const faixa = (page: import("@playwright/test").Page) => page.getByTestId("erro-opcoes");

test("fiscal: NF-e com as naturezas e a configuração em 500 dá UMA faixa antes do botão de emitir; «Tentar de novo» refaz", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque } = perfil(info);
  const email = `tdapoiof.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Erro Apoio Fiscal", email);
  const api = await apiLogada(page.request, email, { verificarGet: true });
  await api.put("/fiscal/config", configFiscal("Erro Apoio Fiscal Ltda", "Erro Apoio Fiscal"));

  await test.step("com a API no ar não há faixa", async () => {
    await page.goto("/fiscal/nfe/novo");
    await expect(page.getByRole("heading", { level: 1, name: "Nova NF-e" })).toBeVisible();
    await expect(faixa(page)).toHaveCount(0);
  });

  await test.step("naturezas e configuração falham: uma faixa só com os dois nomes, acima dos botões de emitir", async () => {
    // roteiro:erro-lista:ok duas consultas de apoio caem juntas e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
    const rotas = [await falharLista(page, NATUREZAS, 1), await falharLista(page, CONFIG_FISCAL, 1)];
    await page.goto("/fiscal/nfe/novo");
    await expect(page.getByRole("heading", { level: 1, name: "Nova NF-e" })).toBeVisible();
    await expect(faixa(page)).toHaveCount(1);
    await expect(faixa(page)).toContainText("Não foi possível carregar as naturezas de operação e a configuração fiscal da loja.");
    await verificaNaTela(faixa(page), "faixa de apoio da NF-e");
    // o botão de emitir segue onde estava (regra 11) e a faixa vem antes dele na página
    const emitir = page.getByTestId("salvar-emitir-nota");
    await expect(emitir).toBeVisible();
    const caixaFaixa = await faixa(page).boundingBox();
    const caixaEmitir = await emitir.boundingBox();
    expect((caixaFaixa?.y ?? Infinity) < (caixaEmitir?.y ?? 0)).toBe(true);
    const tentar = faixa(page).getByRole("button", { name: "Tentar novamente" });
    if (toque) {
      conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
      await verificaLayout(page);
    }
    await tentar.click();
    await expect(faixa(page)).toHaveCount(0);
    for (const r of rotas) {
      expect(r.falhas()).toBe(1);
      await r.parar();
    }
  });

  await test.step("só as naturezas falham: a faixa nomeia só elas", async () => {
    // roteiro:erro-lista:ok só uma das consultas de apoio cai e a faixa nomeia só ela: não é o passo de uma lista (CasoDeErro)
    const f = await falharLista(page, NATUREZAS, 1);
    await page.goto("/fiscal/nfe/novo");
    await expect(faixa(page)).toHaveCount(1);
    await expect(faixa(page)).toContainText("Não foi possível carregar as naturezas de operação.");
    await expect(faixa(page)).not.toContainText("configuração fiscal");
    await faixa(page).getByRole("button", { name: "Tentar novamente" }).click();
    await expect(faixa(page)).toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  await test.step("divergências: sem as lojas a faixa avisa e o filtro volta com «Tentar de novo»", async () => {
    // roteiro:erro-lista:ok o filtro de lojas é apoio da tela, não a lista dela (a das divergências segue com o próprio erro)
    const f = await falharLista(page, LOJAS, 1);
    await page.goto("/fiscal/divergencias");
    await expect(faixa(page)).toHaveCount(1);
    await expect(faixa(page)).toContainText("Não foi possível carregar as lojas.");
    await faixa(page).getByRole("button", { name: "Tentar novamente" }).click();
    await expect(faixa(page)).toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });
});

test("fiscal: NFS-e sem a configuração avisa; a tela da configuração mostra o erro em vez de girar sem fim", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque, celular } = perfil(info);
  const email = `tdapoiofs.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Erro Apoio NFSe", email);
  const api = await apiLogada(page.request, email, { verificarGet: true });
  await api.put("/fiscal/config", configFiscal("Erro Apoio NFSe Ltda", "Erro Apoio NFSe"));

  await test.step("formulário da NFS-e: uma faixa no alto, com o botão de emitir no lugar", async () => {
    // roteiro:erro-lista:ok a configuração é apoio do formulário: a faixa é a do conjunto, não o passo de uma lista (CasoDeErro)
    const f = await falharLista(page, CONFIG_NFSE, 1);
    await page.goto("/fiscal/nfse/novo");
    await expect(page.getByRole("heading", { level: 1, name: "Nova NFS-e" })).toBeVisible();
    await expect(faixa(page)).toHaveCount(1);
    await expect(faixa(page)).toContainText("Não foi possível carregar a configuração da NFS-e.");
    await verificaNaTela(faixa(page), "faixa de apoio da NFS-e");
    const tentar = faixa(page).getByRole("button", { name: "Tentar novamente" });
    if (toque) conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
    await tentar.click();
    await expect(faixa(page)).toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  await test.step("tela da configuração da NFS-e: erro com «Tentar de novo» e depois a tela", async () => {
    const caso: CasoDeErro = {
      nome: "configuração da NFS-e",
      url: "/fiscal/nfse/configuracoes",
      api: CONFIG_NFSE,
      erro: "Não foi possível carregar a configuração da NFS-e",
      depois: (p) => p.getByRole("heading", { level: 1, name: "Configurar a emissão de NFS-e" }),
      // no celular o título e o «Voltar» ficam no alto também durante a falha: o que não pode aparecer é o formulário
      ausente: celular ? (p) => p.getByTestId("nfse-im") : undefined,
    };
    await conferirErroDeLista(page, caso, { toque });
    if (celular) await expect(page.getByTestId("nfse-im")).toBeVisible();
  });
});
