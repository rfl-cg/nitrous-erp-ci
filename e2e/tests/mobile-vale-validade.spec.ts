import { expect, test, type Route } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { sqlNoBanco } from "./helpers/banco";
import { entrar } from "./helpers/empresa";
import { vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { formatarBR as br, hoje, somarDias } from "./datas";

// data-real-arquivo: o prazo padrão, a validade e o vencido são contados a partir do dia de hoje do servidor (hoje + N dias); a asserção usa a mesma base

// VALE-03 — vale-compra com validade: prazo padrão em Configurações de vendas, data no vale (coluna no computador, campo no cartão
// do celular), filtro «Vencidos», prorrogar e usar o vale prorrogado numa venda. Roda no computador e nos perfis de toque.
// O vencido só nasce mudando a data no banco (a API não aceita validade passada): com E2E_DB (nome do banco da pilha;
// E2E_PG_CONTAINER troca o container) o teste faz isso por docker exec. Sem ela, a resposta da lista é trocada (page.route) para
// mostrar o vale como vencido até a prorrogação, que vai à API de verdade.

test("vale-compra: prazo padrão, vencido, prorrogar e usar na venda", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const contexto = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1920, height: 1080 } });
  const page = await contexto.newPage();
  // Uma ação travada deve indicar o controle que falhou antes da limpeza do contexto.
  page.setDefaultTimeout(30_000);
  const { erros } = vigiarErrosDaPagina(page);
  try {
    const api = await empresaPorApi(request, { prefixo: "vale-validade", empresa: "Mercado Vale Validade", nome: "Admin Vale" }, info);
    await entrar(page, api.email, { aguardarSaida: true });
    const call = api.chamar;
    const lojas = await call("GET", "/lojas");
    const cliente = await call("POST", "/clientes", { tipo_pessoa: "PF", nome: "Consumidor Vale" });
    const produto = await call("POST", "/produtos", { nome: "Arroz Vale", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "8" }] });
    const formas = await call("GET", "/formas-pagamento");
    const formaVale = formas.find((f: { tipo: string }) => f.tipo === "vale").id;

    // Configurações de vendas: prazo padrão de 30 dias
    await page.goto("/vendas/auxiliares?aba=config");
    const prazo = page.getByLabel("Prazo padrão do vale-compra em dias");
    await expect(prazo).toHaveValue("0");
    await prazo.fill("30");
    await page.getByTestId("salvar-config-vendas").click();
    await expect(page.getByText("Configurações salvas")).toBeVisible();
    expect((await call("GET", "/vendas-config")).vale_validade_dias).toBe(30);

    // vale avulso pela tela: sem data escolhida, nasce com hoje + 30
    await page.goto("/vendas/vale-compras");
    await page.getByTestId("novo-vale").click();
    await expect(page.getByText(`Vazio = 30 dias (${br(somarDias(hoje(), 30))})`)).toBeVisible();
    await page.getByLabel("Valor do vale").fill("25,00");
    await page.getByTestId("emitir-vale").click();
    await expect(page.getByText(/Vale VC-[A-Z0-9]{8} emitido/)).toBeVisible();
    const linhas = page.getByTestId("linha-vale");
    await expect(linhas).toHaveCount(1);
    await expect(linhas.first()).toContainText(br(somarDias(hoje(), 30)));

    // outro vale, que vai vencer
    const vale = await call("POST", "/vales-compra", { valor: "40,00", validade: somarDias(hoje(), 1) });
    const ontem = somarDias(hoje(), -1);
    let falso = false;
    if (!sqlNoBanco(`UPDATE vales_compra SET validade = '${ontem}' WHERE id = '${vale.id}'`)) {
      falso = true;
      const vencido = (v: { id: string; situacao: string; validade: string | null }) => (v.id === vale.id ? { ...v, situacao: "vencido", validade: ontem } : v);
      await page.route(/\/v1\/vales-compra(\?.*)?$/, async (route: Route) => {
        if (!falso || route.request().method() !== "GET") return route.fallback();
        const r = await route.fetch();
        const corpo = await r.json();
        const sit = new URL(route.request().url()).searchParams.get("situacao");
        const itens = sit === "vencido" ? [vencido(await call("GET", `/vales-compra/${vale.id}`))] : corpo.items.map(vencido);
        await route.fulfill({ response: r, json: { ...corpo, items: itens, total: itens.length } });
      });
    }
    await page.reload();
    await expect(linhas).toHaveCount(2);
    const linhaVale = linhas.filter({ hasText: vale.codigo });
    await expect(linhaVale).toContainText("Vencido");
    await expect(linhaVale).toContainText(br(ontem));
    await expect(linhas.filter({ hasText: "Não vence" })).toHaveCount(0);

    // filtro «Vencidos»
    await page.getByLabel("Situação do vale").selectOption("vencido");
    await expect(linhas).toHaveCount(1);
    await expect(linhas.first()).toContainText(vale.codigo);

    // sem rolagem lateral, nos dois temas
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: `Estouro horizontal (${tema})` });
    }

    // prorrogar: data de hoje não é aceita pelo campo (mínimo amanhã); 15 dias passa e o vale volta a ter saldo
    await page.getByLabel(`Prorrogar vale ${vale.codigo}`).click();
    const dialogo = page.getByRole("dialog");
    await expect(dialogo).toContainText(`Vencido em ${br(ontem)}`);
    await expect(dialogo).toContainText("R$ 40,00");
    const novaData = somarDias(hoje(), 15);
    await dialogo.getByLabel("Nova validade do vale").fill(novaData);
    falso = false;
    await dialogo.getByTestId("confirmar-prorrogar").click();
    await expect(page.getByText(`Vale ${vale.codigo} válido até ${br(novaData)}`)).toBeVisible();
    await page.getByLabel("Situação do vale").selectOption("ativo");
    const prorrogado = linhas.filter({ hasText: vale.codigo });
    await expect(prorrogado).toContainText("Com saldo");
    await expect(prorrogado).toContainText(br(novaData));

    // o vale prorrogado paga a venda
    await call("POST", "/vendas", {
      cliente_id: cliente.id, data: hoje(), itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "15,00" }],
      parcelas: [{ vencimento: hoje(), valor: "15,00", forma_id: formaVale, vale_codigo: vale.codigo }],
    });
    await page.reload();
    await expect(linhas.filter({ hasText: vale.codigo })).toContainText("R$ 25,00");

    // o detalhe mostra a validade
    await linhas.filter({ hasText: vale.codigo }).getByText(vale.codigo).first().click();
    await expect(page.getByLabel("Validade do vale")).toHaveValue(br(novaData));
    expect(erros).toEqual([]);
  } finally {
    await contexto.close();
  }
});
