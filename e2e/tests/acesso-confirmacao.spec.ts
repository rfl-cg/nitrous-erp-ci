import { expect, test, type Page, type Route } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { sqlNoBanco } from "./helpers/banco";
import { SENHA, entrar } from "./helpers/empresa";
import { conferirNosTemas, semRolagemLateral } from "./helpers/layout";
import { API_BASE as base } from "./helpers/ambiente";

// PERM-19: ação perigosa pede confirmação. O 403 «confirmacao-necessaria» abre a ÚNICA janela de confirmação do Shell (a mesma da reconfirmação
// de identidade); com a prova, o cliente da API repete o pedido sozinho (cabeçalho X-Prova-Acesso). Roda no computador e em todos os perfis
// de toque (o nome acesso-confirmacao entra na seleção `toque` do playwright.config.ts).
//
// Com E2E_DB (pilha própria) o desafio é o do servidor: a empresa liga «config.grupos» na tela de ações perigosas (API) e o módulo vai para «ativo».
// Sem banco, o 403 e a prova são simulados por page.route e o spec confere o lado do navegador (a janela, o cabeçalho e a repetição). O lado do
// servidor (compat/ativo, uso único, vínculo, validade, agentes) é o do TestAcessoPERM19, em Go.

const GRUPO = "Grupo perigoso E2E";

function desafioFalso(metodos: string[]) {
  return JSON.stringify({
    type: "/problemas/confirmacao-necessaria",
    title: "Confirmação necessária",
    status: 403,
    detail: "Esta ação pede que você confirme que é você.",
    desafio_id: "desafio-e2e",
    acao: "config.grupos",
    metodos,
    validade_s: 300,
  });
}

async function simular(page: Page, metodos: string[]) {
  const visto: { prova?: string; pedidos: number } = { pedidos: 0 };
  await page.route("**/v1/grupos-acesso", async (route: Route) => {
    if (route.request().method() !== "POST") return route.fallback();
    visto.pedidos++;
    const prova = route.request().headers()["x-prova-acesso"];
    // roteiro:problema-json:ok o 403 do §14.2 leva desafio_id, acao e metodos além do problema padrão, que respostaProblema não monta
    if (!prova) return route.fulfill({ status: 403, contentType: "application/problem+json", body: desafioFalso(metodos) });
    visto.prova = prova;
    return route.fallback();
  });
  await page.route("**/v1/auth/confirmar", (route: Route) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ prova: "nsp_e2e_prova", validade_s: 60 }) }));
  return visto;
}

async function novoGrupo(page: Page) {
  await page.goto("/configuracoes/grupos");
  await page.getByRole("button", { name: "Novo grupo" }).click();
  await page.getByRole("dialog").getByLabel("Nome", { exact: true }).fill(GRUPO);
}

test("ação perigosa: a janela única pede a senha e o pedido se repete sozinho com a prova", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "confirmacao", empresa: "Confirmação E2E", nome: "Dono Confirmação", base }, info);
  await entrar(page, api.email, { exato: true, titulo: "Dono" });

  // liga a ação (compat não pergunta nada) e só então põe o módulo em «ativo»
  await api.put("/configuracoes/acoes-perigosas", { acoes: [{ acao: "config.grupos", ligada: true, metodo: "senha", janela_min: 0 }] });
  const real = sqlNoBanco(`UPDATE acesso_config SET modo = '{"config":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${api.email}')`);
  const visto = real ? null : await simular(page, ["senha"]);

  await novoGrupo(page);
  const salvar = () => page.getByRole("dialog").getByRole("button", { name: "Salvar grupo" }).click();

  // desistir: a janela fecha e nada é criado
  await salvar();
  const janela = page.getByTestId("conf-form");
  await expect(janela).toBeVisible();
  await expect(page.getByTestId("conf-senha")).toBeVisible();
  await conferirNosTemas(page, info, "01-confirmacao");
  await semRolagemLateral(page, { referencia: "janela", repetir: true });
  await janela.getByRole("button", { name: "Cancelar" }).click();
  await expect(janela).toBeHidden();
  if (!(await page.getByRole("dialog").getByLabel("Nome", { exact: true }).isVisible())) await novoGrupo(page);

  // senha errada (só com o servidor de verdade): a janela fica aberta e explica
  await page.getByRole("dialog").getByLabel("Nome", { exact: true }).fill(GRUPO);
  await salvar();
  await expect(janela).toBeVisible();
  if (real) {
    await page.getByTestId("conf-senha").fill("senha-errada-xyz");
    await page.getByTestId("conf-confirmar").click();
    await expect(janela).toBeVisible();
    await expect(page.getByTestId("conf-senha")).toHaveValue("senha-errada-xyz");
  }

  // senha certa: a janela fecha e o grupo é criado pela repetição automática do pedido
  await page.getByTestId("conf-senha").fill(SENHA);
  await page.getByTestId("conf-confirmar").click();
  await expect(janela).toBeHidden();
  await expect(page.getByRole("dialog").getByLabel("Nome", { exact: true })).toBeHidden();
  await expect(page.locator("tr, .lista-cartoes article").filter({ hasText: GRUPO }).first()).toBeVisible();
  if (visto) {
    expect(visto.prova, "o pedido repetido leva a prova no cabeçalho").toBe("nsp_e2e_prova");
    expect(visto.pedidos, "pedido original + a repetição, e nenhum a mais").toBeGreaterThanOrEqual(2);
  }
});

test("ação perigosa sem método para a pessoa: a janela explica como ligar a verificação em duas etapas", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "confirmacao.sem", empresa: "Confirmação sem método E2E", nome: "Dono Sem Método", base }, info);
  await entrar(page, api.email, { exato: true, titulo: "Dono" });
  await simular(page, []);
  await novoGrupo(page);
  await page.getByRole("dialog").getByRole("button", { name: "Salvar grupo" }).click();
  await expect(page.getByTestId("conf-sem-metodo")).toContainText("duas etapas");
  await expect(page.getByTestId("conf-senha")).toHaveCount(0);
  await conferirNosTemas(page, info, "02-sem-metodo");
  await page.getByTestId("conf-fechar").click();
  await expect(page.getByTestId("conf-form")).toBeHidden();
});
