import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { SENHA } from "./helpers/empresa";
import { avisoDeErro } from "./helpers/aviso";
import { verificaNaTela, emTodasAsLarguras } from "./helpers/layout";
import { hoje } from "./datas";
import { TEMPO } from "./helpers/tempos";

test("recarrega editores de cadastros, itens, estoque, vendas, financeiro e configurações após conflito", async ({
  browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor,
}) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const tamanho = viewport ?? { width: 1366, height: 768 };
  const pagina = await browser.newPage({ baseURL, viewport: tamanho, isMobile, hasTouch, deviceScaleFactor });
  try {
    const { email, chamar, post, put } = await empresaPorApi(pagina.request, { prefixo: "versao.aux", empresa: "Loja Auxiliares", nome: "Admin Auxiliares" }, test.info());
    await post("/primeiro-acesso/encerrar", { acao: "dispensar" });
    const sessao = await pagina.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    expect(sessao.ok(), await sessao.text()).toBeTruthy();

    const cadastros = "/cadastros/auxiliares";
    const itens = "/itens/auxiliares";
    const casos = [
      { rota: cadastros, recurso: "tipos-contato", aba: "Tipos de contato", editar: "Renomear Auxiliar original", salvar: "Salvar", dados: {} },
      { rota: cadastros, recurso: "tipos-endereco", aba: "Tipos de endereço", editar: "Renomear Auxiliar original", salvar: "Salvar", dados: {} },
      { rota: cadastros, recurso: "campos-extras", aba: "Campos extras", editar: "Editar", salvar: "Salvar campo", dados: { entidade: "cliente", tipo: "texto" } },
      { rota: itens, recurso: "unidades", aba: "Unidades", editar: "Editar Auxiliar original", salvar: "Salvar", dados: { sigla: "CX99" } },
      { rota: itens, recurso: "grades", aba: "Grades e variações", editar: "Editar Auxiliar original", salvar: "Salvar grade", nomeCampo: /^Nome da grade\b/, dados: { valores: ["P", "G"] } },
      { rota: itens, recurso: "grupos-produtos", aba: "Grupos de produtos", editar: "Editar Auxiliar original", salvar: "Salvar grupo", dados: {} },
      {
        rota: "/itens/etiquetas", recurso: "modelos-etiqueta", aba: "Modelos", editar: "Editar Auxiliar original", salvar: "Salvar modelo",
        dados: { config: {
          padrao: "personalizado", altura_mm: 25, largura_mm: 63.5, pagina: "a4", colunas: 3, linhas: 11,
          margem_superior_mm: 13, margem_lateral_mm: 7, passo_vertical_mm: 25.4, passo_horizontal_mm: 66,
          fonte: "helvetica", fonte_pt: 8, campos: [{ campo: "nome", x: 2, y: 2, largura: 59, altura: 6 }],
        } },
      },
    ];
    const registros = [];
    for (const caso of casos) {
      const base = "/" + caso.recurso;
      const { id, atualizado_em } = await post(base, { ...caso.dados, nome: "Auxiliar original" });
      registros.push({ ...caso, path: base + "/" + id, versao: atualizado_em });
    }

    let rotaAtual = "";
    for (const { rota, recurso, aba, editar, salvar, nomeCampo, dados, path, versao } of registros) {
      if (rota !== rotaAtual) {
        await pagina.goto(rota);
        rotaAtual = rota;
      }
      await pagina.getByRole("tab", { name: aba, exact: true }).click();
      await pagina.getByRole("button", { name: editar, exact: true }).click();
      const modelo = recurso === "modelos-etiqueta";
      const editor = modelo ? pagina.locator(".eti-grid") : pagina.getByRole("dialog");
      const nome = modelo
        ? editor.getByTestId("nome-modelo")
        : editor.getByRole("textbox", { name: nomeCampo ?? /^Nome(?: \*)?$/ });
      await expect(nome).toHaveValue("Auxiliar original");
      await nome.fill("Rascunho local");

      await put(path, { ...dados, nome: "Edição gravada", versao });
      await editor.getByRole("button", { name: salvar, exact: true }).click();

      const aviso = avisoDeErro(pagina, "Este registro mudou desde que você abriu.");
      await expect(aviso).toBeVisible();
      await expect(nome).toHaveValue("Rascunho local");
      const recarregar = aviso.getByRole("button", { name: "Recarregar" });
      await emTodasAsLarguras(pagina, async () => {
        await verificaNaTela(recarregar, "Ação Recarregar");
      }, { larguras: hasTouch ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
      await recarregar.click();
      await expect(nome).toHaveValue("Edição gravada");
      if (!modelo) await editor.getByRole("button", { name: "Cancelar", exact: true }).click();
    }
    const fornecedor = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor da cotação" });
    const [loja] = await chamar("GET", "/lojas");
    const produto = await post("/produtos", { nome: "Produto da cotação", custo: "10", lojas: [{ loja_id: loja.id, atual: "1" }] });
    const dadosCotacao = {
      data: hoje(),
      fornecedores: [{ fornecedor_id: fornecedor.id, email: "fornecedor@nitrous.test" }],
      itens: [{ item_id: produto.id, quantidade: "2" }],
      obs_fornecedor: "Cotação original",
    };
    const cotacao = await post("/cotacoes", dadosCotacao);
    await pagina.goto(`/estoque/cotacoes/${cotacao.id}/editar`);
    if (tamanho.width < 768) await pagina.getByRole("tab", { name: "Envio" }).click(); // CEL-10: o formulário do celular é em abas
    const observacoes = pagina.getByRole("textbox", { name: /^Para o fornecedor/ });
    await expect(observacoes).toHaveValue("Cotação original");
    await observacoes.fill("Rascunho local");
    await put(`/cotacoes/${cotacao.id}`, { ...dadosCotacao, versao: cotacao.atualizado_em, obs_fornecedor: "Cotação revisada" });
    await pagina.getByTestId("salvar-cotacao").click();

    const aviso = avisoDeErro(pagina, "Este registro mudou desde que você abriu.");
    await expect(aviso).toBeVisible();
    await expect(observacoes).toHaveValue("Rascunho local");
    const recarregar = aviso.getByRole("button", { name: "Recarregar" });
    await emTodasAsLarguras(pagina, async () => {
      await verificaNaTela(recarregar, "Recarregar cotação");
    }, { larguras: hasTouch ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
    const recarregou = pagina.waitForEvent("load"); // «Recarregar» recarrega a página: antes disso, a aba clicada seria a antiga
    await recarregar.click();
    await recarregou;
    if (tamanho.width < 768) await pagina.getByRole("tab", { name: "Envio" }).click(); // o formulário recarregado abre em «Dados»
    await expect(observacoes).toHaveValue("Cotação revisada");

    const fornecedorPublico = await browser.newPage({ viewport: tamanho, isMobile, hasTouch, deviceScaleFactor });
    try {
      await fornecedorPublico.goto(new URL(new URL(cotacao.fornecedores[0].link, baseURL).pathname, baseURL).href);
      const preco = fornecedorPublico.getByRole("textbox", { name: "Preço de Produto da cotação" });
      await preco.fill("12,34");
      await put(`/cotacoes/${cotacao.id}`, { ...dadosCotacao, itens: [{ item_id: produto.id, quantidade: "3" }] });

      const resposta = fornecedorPublico.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes("/publico/cotacoes/"));
      await fornecedorPublico.getByTestId("enviar-resposta").click();
      expect((await resposta).status()).toBe(409);
      await expect(preco).toHaveValue("12,34");
      const recarregarPublica = fornecedorPublico.getByRole("button", { name: "Recarregar" });
      await emTodasAsLarguras(fornecedorPublico, async () => {
        await verificaNaTela(recarregarPublica, "Recarregar resposta de cotação");
      }, { larguras: hasTouch ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
      await recarregarPublica.click();
      await expect(fornecedorPublico.locator('[data-label="Quantidade"]')).toContainText("3");
      await expect(preco).toHaveValue("12,34");
      await fornecedorPublico.getByTestId("enviar-resposta").click();
      await expect(fornecedorPublico.getByTestId("resposta-ok")).toBeVisible();
    } finally {
      await fornecedorPublico.close();
    }

    const canal = await post("/canais-venda", { nome: "Canal original" });
    await pagina.goto("/vendas/auxiliares");
    await pagina.getByRole("tab", { name: "Canais", exact: true }).click();
    await pagina.getByRole("button", { name: "Editar Canal original", exact: true }).click();
    const dialogo = pagina.getByRole("dialog");
    const nomeCanal = dialogo.getByRole("textbox", { name: "Nome do canal" });
    await nomeCanal.fill("Rascunho local");
    await put(`/canais-venda/${canal.id}`, { nome: "Canal revisado", versao: canal.atualizado_em });
    await dialogo.getByRole("button", { name: "Salvar", exact: true }).click();
    await expect(aviso).toBeVisible();
    await expect(nomeCanal).toHaveValue("Rascunho local");
    await emTodasAsLarguras(pagina, async () => {
      await verificaNaTela(recarregar, "Recarregar canal de venda");
    }, { larguras: hasTouch ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
    await recarregar.click();
    await pagina.getByRole("tab", { name: "Canais", exact: true }).click();
    await pagina.getByRole("button", { name: "Editar Canal revisado", exact: true }).click();
    await expect(nomeCanal).toHaveValue("Canal revisado");

    const conta = await post("/financeiro/contas-bancarias", { nome: "Conta original" });
    await pagina.goto("/financeiro/auxiliares");
    await pagina.getByRole("tab", { name: "Contas bancárias", exact: true }).click();
    await pagina.getByRole("button", { name: "Editar Conta original", exact: true }).click();
    const nomeConta = dialogo.getByTestId("conta-nome");
    await nomeConta.fill("Rascunho local");
    await put(`/financeiro/contas-bancarias/${conta.id}`, { nome: "Conta revisada", versao: conta.atualizado_em });
    await dialogo.getByTestId("salvar-conta").click();
    await expect(aviso).toBeVisible();
    await expect(nomeConta).toHaveValue("Rascunho local");
    await emTodasAsLarguras(pagina, async () => {
      await verificaNaTela(recarregar, "Recarregar conta bancária");
    }, { larguras: hasTouch ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
    await recarregar.click();
    await pagina.getByRole("tab", { name: "Contas bancárias", exact: true }).click();
    await pagina.getByRole("button", { name: "Editar Conta revisada", exact: true }).click();
    await expect(nomeConta).toHaveValue("Conta revisada");

    await pagina.goto("/estoque/auxiliares?aba=config");
    const textoCotacao = pagina.getByRole("textbox", { name: /^Cotações Observações/ });
    await expect(textoCotacao).toBeVisible();
    const { atualizado_em, ...config } = await chamar("GET", "/estoque/configuracoes");
    await textoCotacao.fill("Rascunho local");
    await put("/estoque/configuracoes", { ...config, texto_cotacoes: "Configuração revisada", versao: atualizado_em });
    await pagina.getByTestId("salvar-config").click();
    await expect(aviso).toBeVisible();
    await expect(textoCotacao).toHaveValue("Rascunho local");
    await emTodasAsLarguras(pagina, async () => {
      await verificaNaTela(recarregar, "Recarregar configuração de estoque");
    }, { larguras: hasTouch ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
    await recarregar.click();
    await expect(textoCotacao).toHaveValue("Configuração revisada");
  } finally {
    await pagina.close();
  }
});
