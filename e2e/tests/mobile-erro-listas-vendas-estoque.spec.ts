// TD-ERRO-LISTAS-b: telas de vendas e de estoque com a API em 500 mostram «Não foi possível carregar» e «Tentar de novo»,
// nunca o vazio («Nenhum vale-compra», «Sem metas em…», «Nenhum lote controlado»…); tentar de novo recarrega e, sem dado,
// cai no vazio de verdade. No pedido (ver), 404 continua «Documento não encontrado», agora com «Voltar», e só os outros
// erros viram «Tentar de novo». Computador e os perfis de toque (a regra vem de `perfil(info)`, nunca do nome do perfil).
import { expect, test, type Locator, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { escolherOpcaoToque } from "./helpers/campos";
import { conferirErroDeLista, conferirErroSemRede, type CasoDeErro } from "./helpers/erro-lista";
import { falharLista } from "./helpers/falhar-rota";
import { assentar } from "./helpers/esperas";
import { conferirAlturaDeToque, verificaNaTela } from "./helpers/layout";
import { continuar, escolherCliente } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { abrirFiltros } from "./helpers/pedido-celular";

// `depois` é o vazio de verdade, depois do «Tentar de novo» (a empresa nova não tem dados); antes, ele não pode aparecer
const CASOS: CasoDeErro[] = [
  { nome: "vale-compras", url: "/vendas/vale-compras", api: /\/v1\/vales-compra(\?|$)/, depois: (p) => p.getByText("Nenhum vale-compra", { exact: true }) },
  { nome: "metas", url: "/vendas/auxiliares?aba=metas", api: /\/v1\/metas-venda(\?|$)/, depois: (p) => p.getByText(/^Sem metas em /) },
  { nome: "lotes", url: "/estoque/lotes", api: /\/v1\/lotes-estoque(\?|$)/, depois: (p) => p.getByText("Nenhum lote controlado") },
  // só a leitura com a loja: antes do «quem sou eu» a tela pede a lista sem loja e descarta a resposta (a falha cairia nela)
  { nome: "posição de estoque", url: "/estoque/movimentacoes", api: /\/v1\/produtos\?(.*&)?loja_id=/, depois: (p) => p.getByText("Nenhum produto encontrado") },
  {
    nome: "sugestão de compra",
    url: "/estoque/compras-produtos",
    api: /\/v1\/estoque\/reposicao(\?|$)/,
    depois: (p) => p.getByTestId("sugestao-vazia"),
    abrir: (p) => p.getByTestId("sugestao-de-compra").click(),
  },
];

test("vendas e estoque: tela que falha mostra o erro com «Tentar de novo», não o vazio", async ({ page }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque, celular } = perfil(info);
  await cadastrarEmpresa(page, "Erro Vendas Estoque", `tderrob.${info.project.name}.${Date.now()}@nitrous.test`);

  for (const c of CASOS) {
    const caso =
      celular && c.nome === "posição de estoque"
        ? { ...c, api: /\/v1\/movimentacoes-estoque(\?|$)/, depois: (p: Page) => p.getByText(/Nenhuma movimentação de estoque/) }
        : c;
    await test.step(`${c.nome}: 500`, () => conferirErroDeLista(page, caso, { toque }));
  }

  // CEL-12: no celular a posição por produto é a outra visão da mesma tela
  if (celular) {
    const posicao = { ...CASOS.find((c) => c.nome === "posição de estoque")!, url: "/estoque/movimentacoes?visao=posicao" };
    await test.step("posição de estoque no celular: 500", () => conferirErroDeLista(page, posicao, { toque }));
  }

  await test.step("vale-compras: sem rede", () => conferirErroSemRede(page, CASOS[0]!));
});

test("vendas: pedido que não existe (404) mostra «Documento não encontrado» com «Voltar»; outro erro, «Tentar de novo»", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Vendas 404", `tderrob404.${info.project.name}.${Date.now()}@nitrous.test`);
  const api = /\/v1\/vendas\/[0-9a-f-]{36}(\?|$)/;

  await test.step("404 da API", async () => {
    await page.goto(`/vendas/${crypto.randomUUID()}`);
    await expect(page.getByText("Documento não encontrado")).toBeVisible();
    await expect(page.getByText("Não foi possível carregar")).toHaveCount(0);
    const voltar = page.getByRole("link", { name: "Voltar" });
    await expect(voltar).toBeVisible();
    if (toque) conferirAlturaDeToque((await voltar.boundingBox())?.height ?? 0);
    await voltar.click();
    await expect(page).toHaveURL(/\/vendas(\?|$)/);
  });

  await test.step("500 e depois 404", async () => {
    // a 1ª chamada falha com 500 (erro com «Tentar de novo»); a seguinte chega à API, que responde 404 (não encontrado)
    const f = await falharLista(page, api, 1);
    await page.goto(`/vendas/${crypto.randomUUID()}`);
    const erro = page.getByRole("alert").filter({ hasText: "Não foi possível carregar a venda" });
    await expect(erro).toBeVisible();
    await expect(page.getByText("Documento não encontrado")).toHaveCount(0);
    await erro.getByRole("button", { name: "Tentar novamente" }).click();
    await expect(page.getByText("Documento não encontrado")).toBeVisible();
    await expect(erro).toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });
});

// UX-24: opções e detalhes que caíam calados. Opções de um campo (modelos do pedido, filtro de situação, condições da compra) mostram
// «Não foi possível carregar …» com «Tentar de novo» ao lado do campo; o detalhe do ajuste (gaveta) mostra o erro no lugar do vazio.
// Tentar de novo carrega de verdade. Computador e perfis de toque (44 px no toque, pela regra de `perfil(info)`).
test("vendas e estoque: opções e detalhe que falham avisam com «Tentar de novo» (UX-24)", async ({ page }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque, celular } = perfil(info);
  const email = `ux24.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Erro Opcoes UX24", email);
  const { get, post } = await apiLogada(page.request, email, { verificarGet: true });
  const me = await get("/auth/me");
  const produto = await post("/produtos", { nome: "Produto UX24", custo: "10,00", lojas: [{ loja_id: me.loja_atual.id, atual: "20" }] });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente UX24", email: emailUnico("cliente.ux24", info) });
  await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor UX24", razao_social: "Fornecedor UX24 Ltda", documento: "04221987000125", email: emailUnico("forn.ux24", info) });
  await post("/modelos-pedido", { etapa: "venda", nome: "Modelo UX24", itens: [{ item_id: produto.id, quantidade: "1" }] });
  await post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: produto.id, quantidade: "2" }] });
  await post("/financeiro/condicoes-pagamento", { nome: "Condição UX24", parcelas: [{ base: "emissao", dias: 30, percentual: "100" }] });

  /** O aviso está na tela, o botão tem 44 px no toque, e «Tentar de novo» chega à API (a falha é só a 1ª chamada). */
  const tentarDeNovo = async (aviso: Locator, nome: string) => {
    await assentar(page); // a gaveta ainda deslizando mediria fora da janela
    await verificaNaTela(aviso, nome);
    await expect(aviso).toContainText(/Não foi possível carregar/);
    const b = aviso.getByRole("button", { name: "Tentar novamente" });
    if (toque) conferirAlturaDeToque((await b.boundingBox())?.height ?? 0);
    await b.click();
    await expect(aviso).toHaveCount(0);
  };

  await test.step("modelos no formulário de venda", async () => {
    const f = await falharLista(page, /\/v1\/modelos-pedido(\?|$)/, 1);
    await page.goto("/vendas/novo?completo=1");
    await escolherCliente(page, "Cliente UX24");
    await continuar(page);
    const aviso = page.getByRole("alert").filter({ hasText: "Não foi possível carregar os modelos." });
    await expect(aviso).toBeVisible();
    await expect(page.getByTestId("comecar-de-modelo")).toHaveCount(0);
    await tentarDeNovo(aviso, "aviso dos modelos");
    await expect(page.getByTestId("comecar-de-modelo")).toBeVisible();
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  await test.step("filtro de situação na lista de vendas", async () => {
    const f = await falharLista(page, /\/v1\/situacoes-pedido(\?|$)/, 1);
    await page.goto("/vendas");
    const aviso = page.getByRole("alert").filter({ hasText: "Não foi possível carregar as situações." });
    await expect(aviso).toBeVisible();
    await tentarDeNovo(aviso, "aviso das situações");
    // no celular as situações são escolhidas na folha «Filtrar»
    if (perfil(info).celular) {
      await abrirFiltros(page, info);
      await expect.poll(() => page.getByRole("group", { name: "Situação" }).getByRole("button").count()).toBeGreaterThan(1);
      await page.keyboard.press("Escape");
    } else await expect.poll(() => page.locator('select[aria-label="Situação"] option').count()).toBeGreaterThan(1);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  await test.step("detalhe do ajuste de estoque", async () => {
    const f = await falharLista(page, /\/v1\/ajustes-estoque\/[0-9a-f-]{36}(\?|$)/, 1);
    await page.goto("/estoque/ajustes");
    if (perfil(info).celular) await page.getByRole("button", { name: /Ajuste nº/ }).first().click();
    else await page.locator("button.linha-abrir").first().click();
    const erro = page.getByRole("alert").filter({ hasText: "Não foi possível carregar o ajuste" });
    await expect(erro).toBeVisible();
    await expect(erro).toContainText("Falha simulada");
    await tentarDeNovo(erro, "erro do ajuste");
    await expect(page.getByRole("heading", { name: /^Ajuste nº \d+$/ })).toBeVisible();
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  await test.step("contagem das compras atrasadas: o atalho fica e filtra", async () => {
    const f = await falharLista(page, /\/v1\/compras-produtos\/atrasadas\/contagem(\?|$)/, 99);
    await page.goto("/estoque/compras-produtos");
    const chip = page.getByTestId("filtro-compras-atrasadas");
    await expect(chip).toBeVisible();
    await expect(chip).toContainText("—");
    await expect(chip).toHaveAttribute("title", /Não foi possível contar/);
    const filtrou = page.waitForRequest((r) => r.method() === "GET" && /\/v1\/compras-produtos\?.*atrasadas=true/.test(r.url()));
    await chip.click();
    await filtrou;
    await expect(chip).toHaveAttribute("aria-pressed", "true");
    expect(f.falhas()).toBeGreaterThanOrEqual(1);
    await f.parar();
  });

  await test.step("condições de pagamento da compra", async () => {
    const f = await falharLista(page, /\/v1\/financeiro\/condicoes-pagamento(\?|$)/, 1);
    await page.goto("/estoque/compras-produtos/nova");
    if (celular) {
      // CEL-10: no celular a compra nova é em etapas; condições ficam na etapa 3 («Pagamento»)
      await escolherOpcaoToque(page, toque, "Fornecedor", "Fornecedor UX24", /Fornecedor UX24/);
      await page.getByRole("button", { name: "Continuar", exact: true }).click();
      await escolherOpcaoToque(page, toque, "Buscar produto por nome, código ou leitor", "Produto UX24", /Produto UX24/);
      await page.getByRole("button", { name: "Continuar", exact: true }).click();
    }
    const aviso = page.getByRole("alert").filter({ hasText: "Não foi possível carregar as condições de pagamento." });
    await expect(aviso).toBeVisible();
    await expect(page.getByTestId("condicao-pagamento")).toHaveCount(0);
    await aviso.scrollIntoViewIfNeeded();
    await tentarDeNovo(aviso, "aviso das condições");
    await expect(page.getByTestId("condicao-pagamento")).toBeVisible();
    expect(f.falhas()).toBe(1);
    await f.parar();
  });
});
