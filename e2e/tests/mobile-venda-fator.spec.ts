import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { escolherOpcaoToque } from "./helpers/campos";
import { entrar, SENHA } from "./helpers/empresa";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { ateRevisar, irAoPasso } from "./helpers/pedido-passos";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// fator-61b: o orçamento e a venda aberta mostram e guardam a caixa com que a linha foi salva, mesmo que o cadastro tenha mudado; a
// linha nova entra na caixa de hoje.

const salvar = async (page: Page) => {
  await ateRevisar(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page).toHaveURL(/\/orcamentos\/[0-9a-f-]+$/);
};
const abrirItens = async (page: Page, id: string) => {
  await page.goto(`/orcamentos/${id}/editar`);
  await irAoPasso(page, 2);
};
const ean13 = (b12: string) => b12 + ((10 - (b12.split("").reduce((s, d, i) => s + Number(d) * (i % 2 ? 3 : 1), 0) % 10)) % 10);

test("orçamento salvo de novo mantém a caixa da linha; o que se lê agora entra na caixa de hoje", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const touch = perfil(info).toque;
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "caixa", empresa: "Caixa E2E", nome: "Dono Caixa", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidades = await get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  const tabela = (await get("/tabelas-preco"))[0].id as string;
  const vela = (await post("/produtos", { nome: "Vela Perfumada", unidade_id: un.id, custo: "1,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor: "3,00" }], lojas: [{ loja_id: loja, atual: "100" }] })).id as string;
  const codigo = ean13("178910061010");
  const caixaVela = (fator: string, preco: string) => ({ nome: "Caixa de velas", sigla: "CXV", fator, uso: "venda", preco_venda: preco, codigo_barras: codigo });
  const caixa = (await post(`/produtos/${vela}/embalagens`, caixaVela("12", "30,00"))).embalagens[0].id as string;
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Caixa", email: "cliente.caixa@nitrous.test" });
  const orc = (await post("/orcamentos", { cliente_id: cliente.id, data: "2026-11-10", itens: [{ item_id: vela, quantidade: "2", embalagem_id: caixa }] })).id as string;
  await put(`/produtos/${vela}/embalagens/${caixa}`, caixaVela("6", "15,00"));
  const gravado = async () => {
    const o = await get(`/orcamentos/${orc}`);
    return [o.total, ...o.itens.map((i: { quantidade: string; embalagem_fator: string }) => `${i.quantidade}/${i.embalagem_fator}`)];
  };

  await entrar(page, email, { aguardarSaida: true });

  // ---- sem mexer na linha: a tela mostra a caixa de 12 e grava 12 ----
  await abrirItens(page, orc);
  const unidade = page.getByTestId("unidade-da-linha");
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 CXV com 12 cada: 24 UN");
  await expect(unidade.locator("option:checked")).toContainText("12 UN");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await salvar(page);
  expect(await gravado()).toEqual(["60.00", "24/12"]);

  // ---- o código da caixa lido agora traz a caixa de 6, em linha própria ----
  await abrirItens(page, orc);
  await escolherOpcaoToque(page, touch, "Buscar produto por nome, código ou leitor", codigo, /Vela Perfumada/);
  await expect(page.getByTestId("conta-embalagem")).toHaveCount(2);
  await expect(page.getByTestId("conta-embalagem").nth(1)).toContainText("1 CXV com 6 cada: 6 UN");
  await salvar(page);
  expect(await gravado()).toEqual(["75.00", "24/12", "6/6"]);

  // ---- embalagem excluída do cadastro: a linha salva segue com a sigla e o fator ----
  const o = await get(`/orcamentos/${orc}`);
  await put(`/orcamentos/${orc}`, { cliente_id: cliente.id, data: "2026-11-10", itens: [{ item_id: vela, quantidade: "2", embalagem_id: caixa, valor_unit: "30,00", fator: "12" }], versao: o.atualizado_em });
  const { access_token } = await (await request.post(`${base}/v1/auth/login`, { data: { email, senha: SENHA } })).json();
  const excluida = await request.delete(`${base}/v1/produtos/${vela}/embalagens/${caixa}`, { headers: { Authorization: `Bearer ${access_token}` } });
  expect(excluida.ok(), await excluida.text()).toBe(true);
  await abrirItens(page, orc);
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 CXV com 12 cada: 24 UN");
  await expect(unidade.locator("option:checked")).toContainText("CXV · 12 UN");
  // preço apagado: a prévia das promoções continua respondendo para a linha da embalagem que saiu do cadastro
  const preco = page.getByLabel("Valor de Vela Perfumada");
  const previa = page.waitForResponse((r) => r.url().includes("/v1/promocoes/simular"));
  await preco.fill("");
  expect((await previa).status()).toBe(200);
  await preco.fill("30,00");
  await salvar(page);
  expect(await gravado()).toEqual(["60.00", "24/12"]);
});

test("fator trocado com o pedido aberto: o erro aparece na linha e o pedido é salvo sem recarregar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "caixaaba", empresa: "Caixa Aba E2E", nome: "Dono Aba", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidades = await get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  const tabela = (await get("/tabelas-preco"))[0].id as string;
  const vela = (await post("/produtos", { nome: "Vela Perfumada", unidade_id: un.id, custo: "1,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor: "3,00" }], lojas: [{ loja_id: loja, atual: "100" }] })).id as string;
  const caixaVela = (fator: string) => ({ nome: "Caixa de velas", sigla: "CXV", fator, uso: "venda" });
  const caixa = (await post(`/produtos/${vela}/embalagens`, caixaVela("12"))).embalagens[0].id as string;
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Aba", email: "cliente.aba@nitrous.test" });
  const orc = (await post("/orcamentos", { cliente_id: cliente.id, data: "2026-11-10", itens: [{ item_id: vela, quantidade: "2" }] })).id as string;

  await entrar(page, email, { aguardarSaida: true });
  await abrirItens(page, orc);
  const unidade = page.getByTestId("unidade-da-linha");
  await unidade.selectOption(caixa);
  await put(`/produtos/${vela}/embalagens/${caixa}`, caixaVela("6"));
  await ateRevisar(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page.locator(".emb-conta.neg")).toContainText("O fator desta embalagem foi alterado no cadastro"); // volta ao passo dos itens
  if (!perfil(info).toque) {
    // em 1366 px a mensagem quebra dentro da grade, em vez de esticar a coluna numa linha só até ser cortada na borda
    await page.setViewportSize({ width: 1366, height: 768 });
    const cortada = await page.locator(".emb-conta.neg").evaluate((el) => {
      let pai = el.parentElement;
      while (pai && !/auto|scroll|hidden/.test(getComputedStyle(pai).overflowX)) pai = pai.parentElement;
      return el.getBoundingClientRect().right > (pai?.getBoundingClientRect().right ?? window.innerWidth) + 0.5;
    });
    expect(cortada).toBe(false);
    const linhas = await page.locator(".emb-conta.neg").evaluate((el) => {
      const texto = document.createRange();
      texto.selectNodeContents(el);
      return texto.getClientRects().length;
    });
    expect(linhas).toBeGreaterThan(1);
  }
  await unidade.selectOption("");
  await expect(unidade.locator(`option[value="${caixa}"]`)).toContainText("6 UN");
  await unidade.selectOption(caixa);
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 CXV com 6 cada: 12 UN");
  await salvar(page);
  expect((await get(`/orcamentos/${orc}`)).itens[0].quantidade).toBe("12");
});
