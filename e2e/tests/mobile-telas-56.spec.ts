import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { escolherOpcaoToque } from "./helpers/campos";
import { continuar, escolherCliente } from "./helpers/pedido-passos";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { CNPJ_LOJA, configFiscal } from "./helpers/nfse";
import { abrirAcoes, abrirFiltros, aplicarFiltros, linhaDoNumero, reabrirFiltros } from "./helpers/pedido-celular";
import { notaNoCelular, parteDaNota } from "./helpers/nota-celular";

// Pacote telas-56: filtro de loja e ações de linha na lista de vendas, «Adicionar novo» vendedor, aviso do crédito pré-autorizado,
// coluna «Tipo» da NF-e e «Informar local de embarque». Só rascunhos: nada vai à SEFAZ.

test("lista de vendas, vendedor novo, aviso de crédito, coluna Tipo e local de embarque", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  const page = await ctx.newPage();
  const semRolagem = () => semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
  try {
    await page.clock.setFixedTime(MEIO_DIA_FISCAL);
    const api = await empresaPorApi(page.request, { prefixo: "telas56", empresa: "Telas 56 E2E", nome: "Dona Telas", base, verificarGet: true }, info);
    await api.put("/fiscal/config", configFiscal("Mercado Telas Ltda", "Mercado Telas", CNPJ_LOJA));
    const [lojas, unidades, naturezas, situacoes, formas] = await Promise.all([api.get("/lojas"), api.get("/unidades"), api.get("/fiscal/naturezas?per_page=100"), api.get("/situacoes-pedido?etapa=venda"), api.get("/formas-pagamento")]);
    await api.post("/lojas", { nome: "Zona Filial" }); // depois da primeira loja na ordem do nome: o login continua nela
    const produto = await api.post("/produtos", { nome: "Café torrado", ncm: "09012100", unidade_id: unidades[0].id, custo: "2", valor_venda: "10", lojas: [{ loja_id: lojas[0].id, atual: "50" }] });
    const cliente = await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Comercial Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1,
      enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP" }] });
    const concretizada = situacoes.find((s: { etapa: string; nome: string }) => s.etapa === "venda" && s.nome === "Concretizada");
    const venda = await api.post("/vendas", { cliente_id: cliente.id, data: DIA_FISCAL, situacao_id: concretizada.id,
      itens: [{ item_id: produto.id, quantidade: "2", valor_unit: "10" }], parcelas: [{ vencimento: DIA_FISCAL, valor: "20", forma_id: formas[0].id }] });
    const natureza = naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
    // data fixa: a lista abre no mês do relógio do navegador (DIA_FISCAL), e sem ela a nota levaria o dia do servidor
    const nota = await api.post("/fiscal/nfe", { natureza_id: natureza.id, emissao: MEIO_DIA_FISCAL, destinatario: { pessoa_id: cliente.id }, itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "10" }] });

    await entrar(page, api.email, { aguardarSaida: true });

    // filtro de loja: a outra loja não tem a venda
    await page.goto("/vendas");
    // no celular a linha não tem menu: ela abre a venda, onde estão as mesmas ações
    const { celular } = perfil(info);
    const acoes = celular ? linhaDoNumero(page, venda.numero_venda) : page.getByRole("button", { name: `Ações do nº ${venda.numero_venda}` });
    await expect(acoes).toBeVisible();
    await abrirFiltros(page, info);
    await page.getByTestId("filtro-loja").selectOption({ label: "Zona Filial" });
    await aplicarFiltros(page, info);
    await expect(acoes).toHaveCount(0);
    await reabrirFiltros(page, info);
    await page.getByTestId("filtro-loja").selectOption({ value: "" });
    await aplicarFiltros(page, info);
    await expect(acoes).toBeVisible();
    await semRolagem();

    // ações da linha
    await acoes.click();
    if (celular) {
      await expect(page.getByTestId("rodape-tarefa").getByRole("button", { name: "Emitir nota", exact: true })).toBeVisible();
      await abrirAcoes(page, info);
      await page.getByRole("button", { name: "Ver no financeiro", exact: true }).click();
    } else {
      await expect(page.getByTestId("emitir-nota-linha")).toBeVisible();
      await page.getByTestId("ver-no-financeiro-linha").click();
    }
    await expect(page).toHaveURL(new RegExp(`/financeiro/contas-a-receber\\?.*origem_id=.*${venda.id}`));

    // vendedor cadastrado sem sair do pedido
    await page.goto("/vendas/novo?completo=1");
    const dados = page.locator("details.mais-dados");
    await expect(dados).toBeAttached();
    if (!(await dados.evaluate((d) => (d as HTMLDetailsElement).open))) await dados.locator("summary").click(); // no toque o bloco nasce fechado
    await page.getByTestId("vendedor-novo").click();
    const janela = page.getByRole("dialog", { name: "Novo vendedor" });
    await janela.getByLabel("Nome do vendedor").fill("Marina Balcão");
    await janela.getByTestId("vendedor-novo-salvar").click();
    await expect(janela).toBeHidden();
    await expect(page.getByRole("combobox", { name: "Vendedor", exact: true }).locator("option:checked")).toHaveText("Marina Balcão");
    await semRolagem();

    // NF-e: a coluna «Tipo» vem desligada e mostra o sentido da nota
    await page.goto("/fiscal/nfe");
    // no celular as colunas viram «Informações da lista», dentro de «Mais ações»
    if (notaNoCelular(page)) {
      await page.getByRole("button", { name: "Mais ações" }).click();
      await page.getByRole("button", { name: "Informações da lista" }).click();
      await page.getByRole("dialog").getByRole("button", { name: "Tipo", exact: true }).click();
      await page.keyboard.press("Escape");
    } else {
      await page.getByRole("button", { name: "Colunas" }).click();
      await page.getByLabel("Tipo", { exact: true }).check();
    }
    await expect(page.getByText(/^(Tipo:?\s*)?Saída$/).first()).toBeVisible(); // célula no computador; no toque, o rótulo vem junto

    // local de embarque: some com o recurso desligado; ligado, só na operação com o exterior
    const embarque = page.getByRole("region", { name: "Exportação" });
    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    await page.getByRole("combobox", { name: "Destino", exact: true }).selectOption("3");
    await parteDaNota(page, "Destinatário");
    await expect(page.getByRole("switch", { name: "Informar local de retirada" })).toBeVisible();
    await expect(embarque).toHaveCount(0);

    await page.goto("/fiscal/auxiliares?aba=configuracoes");
    const chave = page.getByRole("region", { name: "Recursos da NF-e" }).getByRole("switch", { name: "Informar local de embarque na NF-e" });
    await expect(chave).toHaveAttribute("aria-checked", "false");
    await chave.click();
    await expect(chave).toHaveAttribute("aria-checked", "true");

    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    const destino = page.getByRole("combobox", { name: "Destino", exact: true });
    await expect(destino).toBeVisible();
    await expect(embarque).toHaveCount(0);
    await destino.selectOption("3");
    await parteDaNota(page, "Destinatário");
    await embarque.getByRole("switch", { name: "Informar local de embarque" }).click();
    await embarque.getByRole("combobox", { name: "Estado de embarque" }).selectOption("SP");
    await embarque.getByLabel("Local de embarque", { exact: true }).last().fill("Porto de Santos");
    await semRolagem();
    await page.getByTestId("salvar-nota").click();
    await expect.poll(async () => (await api.get(`/fiscal/nfe/${nota.id}`)).exportacao?.local_embarque).toBe("Porto de Santos");

    // aviso do crédito pré-autorizado: o que o servidor confere é coberto pelos testes da API; aqui, só a tela
    await page.route("**/v1/campo/regras", async (rota) => {
      const resposta = await rota.fetch();
      await rota.fulfill({ response: resposta, json: { ...(await resposta.json()), creditos: [{ id: "c1", disponivel: "50.00", validade: "2026-12-31", concedido_por: "Gerente" }] } });
    });
    await page.route("**/v1/campo/conferir*", (rota) => rota.fulfill({ json: { credito_usado: "12.00" } }));
    await page.goto("/vendas/novo?completo=1");
    await escolherCliente(page, "Comercial Serra");
    await continuar(page);
    await escolherOpcaoToque(page, perfil(info).toque, "Buscar produto por nome, código ou leitor", "Café torrado", /Café torrado/);
    await continuar(page); // passo do pagamento
    await expect(page.getByTestId("credito-na-venda")).toContainText("usa R$ 12,00");
    await expect(page.getByTestId("credito-na-venda")).toContainText("restam R$ 38,00");
    await semRolagem();
  } finally {
    await ctx.close();
  }
});
