import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { abrirMenuNoToque, entrarNoModulo } from "./helpers/navegacao";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// SAAS-03: serviço fora do plano. A chave nunca é ativada na pilha compartilhada: a resposta de /conta/servicos é simulada aqui; a
// recusa do servidor é provada nos testes Go (bloqueio_servicos_test.go).

const SERVICOS = {
  ativo: true,
  servicos: [{ codigo: "crm_rotas", nome: "CRM e rotas", descricao: "Rotas de visita e prospecção de clientes.", preco_mensal: "59.90", contratado: false }],
  permissoes: { "rotas.ver": "crm_rotas", "rotas.editar": "crm_rotas" },
};
const NAO_INCLUIDO = "Este serviço não está incluído no plano da empresa.";

/** Abre o menu em «Vendas» e devolve a entrada «CRM de campo», no desenho do perfil. */
async function entradaDoMenu(page: Page, toque: boolean) {
  const nome = /^CRM de campo/;
  if (!toque) {
    await page.getByRole("button", { name: "Vendas", exact: true }).hover();
    return page.getByRole("menu", { name: "Vendas" }).getByRole("menuitem", { name: nome });
  }
  await abrirMenuNoToque(page);
  return (await entrarNoModulo(page, "vendas", "Vendas")).getByRole("link", { name: nome });
}

test("serviço fora do plano: cadeado no menu e na busca, página do serviço e faixa na tela", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = perfil(info).toque;
  await cadastrarEmpresa(page, `Servicos ${info.project.name} ${Date.now()}`, emailUnico("servicos", info));

  // desativado, como o servidor responde hoje: nenhuma marca
  const real = page.waitForResponse((r) => r.url().endsWith("/v1/conta/servicos"));
  await page.goto("/vendas/crm-campo");
  expect(await (await real).json()).toMatchObject({ ativo: false, servicos: [] });
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(page.getByTestId("aviso-servico")).toHaveCount(0);
  await page.goto("/");
  await expect(await entradaDoMenu(page, toque)).not.toContainText("não incluído no plano");
  await page.keyboard.press("Escape");

  await page.route("**/v1/conta/servicos", (r) => r.fulfill({ json: SERVICOS }));
  await page.goto("/");
  const entrada = await entradaDoMenu(page, toque);
  await expect(entrada).toContainText("não incluído no plano");
  await expect(entrada.getByTestId("trava-servico")).toBeVisible();
  await entrada.click();
  await expect(page).toHaveURL(/\/servicos\/crm_rotas/);

  const pagina = page.getByTestId("servico-pagina");
  await expect(pagina.getByRole("heading", { level: 1, name: "CRM e rotas" })).toBeVisible();
  await expect(pagina.getByText(NAO_INCLUIDO)).toBeVisible();
  await expect(pagina.getByText("Rotas de visita e prospecção de clientes.")).toBeVisible();
  await expect(pagina.getByTestId("servico-preco")).toHaveText(/^R\$\s59,90 por mês$/);
  await expect(pagina.getByText("Os dados já registrados continuam disponíveis para consulta e exportação.")).toBeVisible();
  await expect(pagina.getByText("Para contratar, fale com o suporte do Nitrous.")).toBeVisible();
  await expect(pagina.getByRole("button")).toHaveCount(0);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `serviço (${tema}): rolagem lateral` });
    await page.screenshot({ path: info.outputPath(`servico-${tema}.png`), fullPage: true });
  }
  await aplicarTema(page, "light");

  await pagina.getByRole("link", { name: "Consultar os registros" }).click();
  await expect(page).toHaveURL(/\/vendas\/crm-campo/);
  const faixa = page.getByTestId("aviso-servico");
  await expect(faixa).toContainText(NAO_INCLUIDO);
  await semRolagemLateral(page, { mensagem: "faixa do serviço: rolagem lateral" });
  await page.screenshot({ path: info.outputPath("faixa.png") });
  await faixa.getByRole("link", { name: "Ver serviço" }).click();
  await expect(page).toHaveURL(/\/servicos\/crm_rotas/);

  // Ctrl K / busca: a mesma marca, e o mesmo destino
  await page.goto("/");
  await page.getByTestId("busca-global").click();
  const busca = page.getByRole("dialog", { name: "Paleta de comandos" });
  await busca.getByLabel("Busca global").fill("CRM de campo");
  const linha = busca.locator(".cmdk-list .it").filter({ hasText: /^CRM de campo/ });
  await expect(linha.getByTestId("trava-servico")).toBeVisible();
  await linha.click();
  await expect(page).toHaveURL(/\/servicos\/crm_rotas/);

  // tela de outro serviço ou da base não ganha faixa
  await page.goto("/vendas");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(page.getByTestId("aviso-servico")).toHaveCount(0);
});

test("limite do plano: aviso no plano, em lojas e no acesso do funcionário, só com o bloqueio ativado", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await cadastrarEmpresa(page, `Limites ${info.project.name} ${Date.now()}`, emailUnico("limites", info));
  await page.route("**/v1/conta/plano", async (r) => {
    const resposta = await r.fetch();
    await r.fulfill({ response: resposta, json: { ...(await resposta.json()), situacao: "ativa", avisar_teste: false, teste_vencido: false, usuarios: 1, max_usuarios: 2, lojas: 1, max_lojas: 1 } });
  });
  const usuarios = "A empresa usa 1 dos 2 usuários permitidos no plano.";
  const lojas = "A empresa atingiu o limite de 1 loja do plano. Nada é excluído.";

  // desativado: o uso aparece na tela do plano, sem aviso
  await page.goto("/plano");
  await expect(page.getByText("1 de 2")).toBeVisible();
  await expect(page.getByTestId("aviso-limite-usuarios")).toHaveCount(0);
  await expect(page.getByTestId("aviso-limite-lojas")).toHaveCount(0);

  await page.route("**/v1/conta/servicos", (r) => r.fulfill({ json: { ativo: true, servicos: [], permissoes: {} } }));
  await page.goto("/plano");
  await expect(page.getByTestId("aviso-limite-usuarios")).toHaveText(usuarios);
  await expect(page.getByTestId("aviso-limite-lojas")).toHaveText(lojas);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `plano (${tema}): rolagem lateral` });
    await page.screenshot({ path: info.outputPath(`limites-${tema}.png`), fullPage: true });
  }
  await aplicarTema(page, "light");

  await page.goto("/configuracoes/lojas");
  await expect(page.getByTestId("aviso-limite-lojas").first()).toHaveText(lojas);

  await page.goto("/cadastros/funcionarios/novo");
  await page.getByTestId("func-nome").fill("Pessoa do limite");
  const acesso = page.getByRole("switch", { name: "Permitir acesso ao sistema" });
  // no passo a passo (celular) o acesso fica no passo seguinte
  if (!(await acesso.isVisible())) await page.getByTestId("assistente-proximo").click();
  await expect(acesso).toBeVisible();
  await expect(page.getByTestId("aviso-limite-usuarios")).toHaveText(usuarios);
});
