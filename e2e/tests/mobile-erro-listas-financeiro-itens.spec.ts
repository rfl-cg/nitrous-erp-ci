// TD-ERRO-LISTAS-d: telas do financeiro e de itens com a API em 500 mostram «Não foi possível carregar» e «Tentar de novo», nunca
// o vazio («Nenhuma transferência ainda», «Nenhuma promoção», «Sem regras»), o formulário vazio (editar lançamento), a ficha
// «não encontrada» nem o Spinner sem fim (configuração do boleto); tentar de novo recarrega e cai no estado de verdade. As opções
// que nunca carregaram (contas bancárias da transferência) avisam na faixa do campo, sem mudar o formulário. Computador e os
// perfis de toque (a regra vem de `perfil(info)`, nunca do nome do perfil).
// UX-26: o histórico do boleto que falha mostra o erro dentro da janela do boleto, e os lotes da conciliação avisam na faixa.
// UX-25: o editar produto mostra o erro no lugar do Spinner sem fim.
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { conferirErroDeLista, conferirErroSemRede, type CasoDeErro } from "./helpers/erro-lista";
import { falharLista } from "./helpers/falhar-rota";
import { ofx } from "./helpers/ofx";
import { compacta, hoje as hojeBR } from "./datas";
import { conferirAlturaDeToque, verificaNaTela } from "./helpers/layout";
import { continuar, escolherCliente } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { escolherOpcaoToque } from "./helpers/campos";
import { TEMPO } from "./helpers/tempos";

test("financeiro e itens: tela que falha mostra o erro com «Tentar de novo», não o vazio", async ({ page }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque, celular } = perfil(info);
  const email = `tderrod.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Erro Fin Itens", email);

  // dados de preparo pela API: um lançamento, a forma «Boleto» emitindo boletos, um produto e uma tabela de preço por regras
  const api = await apiLogada(page.request, email, { verificarGet: true });
  const despesa = await planoDeContas(api, "despesa");
  const receita = await planoDeContas(api, "receita");
  const contaId = await contaBancaria(api);
  const boleto = await formaDePagamento(api, "boleto");
  const hoje = hojeBR();
  const lanc = (await api.post("/financeiro/contas-a-pagar", { descricao: "Aluguel da loja", competencia: hoje, vencimento: hoje, valor: "1.200,00", plano_conta_id: despesa, forma_pagamento_id: boleto, conta_bancaria_id: contaId })).id as string;
  await api.put(`/financeiro/formas-pagamento/${boleto}`, { nome: "Boleto", tipo: "boleto", conta_bancaria_id: contaId, emite_boleto: true });
  const loja = ((await api.get("/lojas")) as { id: string }[])[0].id;
  // o boleto exige o CNPJ da loja que emite
  await api.put(`/lojas/${loja}/empresa`, { ...(await api.get(`/lojas/${loja}/empresa`)), cnpj: "11222333000181" });
  const produto = (await api.post("/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: loja, atual: "10" }] })).id as string;
  await api.post("/tabelas-preco", { nome: "Atacado", lucro_pct: "10", forma_utilizacao: "regras", lojas: [loja] });
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Erro Embalagem", email: `cliente.${info.project.name}.${Date.now()}@nitrous.test` });
  // UX-26: um boleto gerado (o histórico dele tem «Boleto gerado») e um extrato com um lote de conciliação
  await api.put(`/financeiro/contas-bancarias/${contaId}`, { nome: "Banco do Brasil PJ", banco: "Banco do Brasil", agencia: "1234-5", conta: "12345-6" });
  await api.put(`/financeiro/formas-pagamento/${boleto}/boleto`, { conta_bancaria_id: contaId, banco: "001", formato: "cnab240", carteira: "17", convenio: "1234567" });
  const pagador = (await api.post("/clientes", {
    tipo_pessoa: "PJ", nome: "Mercado Erro Boleto", razao_social: "Mercado Erro Boleto Ltda", documento: "11444777000161", email: `pagador.${info.project.name}.${Date.now()}@nitrous.test`,
    enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }],
  })).id as string;
  const receber = (await api.post("/financeiro/contas-a-receber", { descricao: "Venda a prazo", competencia: hoje, vencimento: hoje, valor: "300,00", pessoa_id: pagador, plano_conta_id: receita, forma_pagamento_id: boleto, conta_bancaria_id: contaId })).id as string;
  const emitidos = await api.post("/financeiro/boletos", { lancamento_ids: [receber] });
  expect(emitidos.gerados, JSON.stringify(emitidos.erros)).toHaveLength(1);
  await api.post("/financeiro/contas-a-pagar", { descricao: "Conta de luz", competencia: hoje, vencimento: hoje, valor: "230,00", plano_conta_id: despesa, forma_pagamento_id: boleto, conta_bancaria_id: contaId });
  const importado = await page.request.post("/v1/financeiro/extratos", {
    headers: api.cabecalho,
    multipart: { conta_id: contaId, arquivo: { name: "extrato.ofx", mimeType: "application/x-ofx", buffer: Buffer.from(ofx([{ data: compacta(hoje), valor: "-230.00", fitid: `UX26${Date.now()}`, memo: "CONTA DE LUZ" }]), "latin1") } },
  });
  expect(importado.ok(), await importado.text()).toBeTruthy();
  const extrato = ((await importado.json()) as { extrato_id: string }).extrato_id;
  // aceita a sugestão (a conta de luz) num lote, como o «Aceitar» da tela
  await api.post(`/financeiro/extratos/${extrato}/lote`, { limite: 1 });
  expect((await api.get(`/financeiro/extratos/${extrato}/lotes`)) as unknown[]).toHaveLength(1);

  const CASOS: CasoDeErro[] = [
    {
      nome: "editar lançamento",
      url: `/financeiro/contas-a-pagar/${lanc}/editar`,
      api: /\/v1\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}(\?|$)/,
      erro: "Não foi possível carregar o lançamento",
      // nunca o formulário vazio, como se fosse um lançamento novo
      depois: (p) => p.getByTestId("lanc-descricao"),
    },
    { nome: "transferências", url: "/financeiro/transferencia", api: /\/v1\/financeiro\/transferencias(\?|$)/, erro: "Não foi possível carregar as transferências", depois: (p) => p.getByText("Nenhuma transferência ainda") },
    {
      nome: "contas da transferência",
      url: "/financeiro/transferencia",
      api: /\/v1\/financeiro\/contas-bancarias(\?|$)/,
      erro: "Não foi possível carregar as contas bancárias",
      faixa: true,
      confere: "anexado", // as `<option>` só ficam no DOM
      // com a falha o campo só tem «Selecione»; depois do «Tentar de novo», as contas da loja
      depois: (p) => p.getByTestId("transf-origem").locator('option:not([value=""])'),
    },
    {
      nome: "configuração do boleto",
      url: "/financeiro/auxiliares",
      api: /\/v1\/financeiro\/formas-pagamento\/[0-9a-f-]{36}\/boleto(\?|$)/,
      erro: "Não foi possível carregar a configuração do boleto",
      depois: (p) => p.getByTestId("boleto-banco"),
      abrir: async (p) => {
        await p.getByRole("tab", { name: "Formas de pagamento" }).click();
        await p.getByTestId("linha-forma").filter({ hasText: "Boleto" }).first().getByRole("button", { name: /Editar/ }).click();
      },
    },
    { nome: "ficha do produto", url: `/itens/produtos/${produto}`, api: /\/v1\/produtos\/[0-9a-f-]{36}(\?|$)/, erro: "Não foi possível carregar o produto", depois: (p) => p.getByRole("heading", { level: 1, name: /Arroz 5 kg/ }) },
    {
      nome: "editar produto",
      url: `/itens/produtos/${produto}/editar`,
      api: /\/v1\/produtos\/[0-9a-f-]{36}(\?|$)/,
      erro: "Não foi possível carregar o cadastro do produto",
      // nunca o Spinner sem fim nem o formulário vazio (UX-25)
      depois: (p) => p.getByTestId("nome"),
    },
    { nome: "promoções", url: "/itens/promocoes", api: /\/v1\/promocoes(\?|$)/, erro: "Não foi possível carregar as promoções", depois: (p) => p.getByText("Nenhuma promoção") },
    {
      nome: "regras de preço",
      url: "/itens/auxiliares",
      api: /\/v1\/tabelas-preco\/[0-9a-f-]{36}\/regras(\?|$)/,
      erro: "Não foi possível carregar as regras de preço",
      depois: (p) => p.getByRole("dialog").getByText("Sem regras", { exact: true }),
      abrir: async (p) => p.getByRole("button", { name: "Regras de preço de Atacado" }).click(),
    },
    // UX-26: o histórico do boleto que falha mostra o erro na janela do boleto (o boleto continua); os lotes da conciliação avisam
    // na faixa (antes sumiam calados e não dava para desfazer um lote)
    {
      nome: "histórico do boleto",
      url: "/financeiro/boletos",
      api: /\/v1\/financeiro\/boletos\/[0-9a-f-]{36}\/eventos(\?|$)/,
      erro: "Não foi possível carregar o histórico do boleto",
      depois: (p) => p.getByRole("dialog").getByText("Boleto gerado"),
      abrir: async (p) => {
        if (celular) {
          await p.locator(".cel-topo-sub").click();
          await p.getByRole("button", { name: "Limpar", exact: true }).click();
          await p.getByTestId("linha-boleto").first().click();
        } else {
          await p.getByTestId("periodo").click();
          await p.getByRole("button", { name: "Todo o período" }).click();
          await p.getByTestId("linha-boleto").first().getByRole("button", { name: /Imprimir boleto/ }).click();
        }
        await expect(p.getByTestId("boleto-documento")).toBeVisible();
      },
    },
    {
      nome: "lotes da conciliação",
      url: `/financeiro/conciliacao/${extrato}`,
      api: /\/v1\/financeiro\/extratos\/[0-9a-f-]{36}\/lotes(\?|$)/,
      erro: "Não foi possível carregar os lotes de conciliação",
      faixa: true,
      confere: "anexado",
      depois: (p) => p.getByTestId("lotes"),
    },
  ];

  for (const c of CASOS) await test.step(`${c.nome}: 500`, () => conferirErroDeLista(page, c, { toque }));

  await test.step("editar lançamento: depois do erro, o formulário vem preenchido", async () => {
    await page.goto(`/financeiro/contas-a-pagar/${lanc}/editar`);
    await expect(page.getByTestId("lanc-descricao")).toHaveValue("Aluguel da loja");
  });

  await test.step("editar produto: depois do erro, o formulário vem preenchido", async () => {
    await page.goto(`/itens/produtos/${produto}/editar`);
    await expect(page.getByTestId("nome")).toHaveValue("Arroz 5 kg");
  });

  await test.step("embalagens na linha da venda: aviso compacto na célula, não a faixa", async () => {
    const f = await falharLista(page, /\/v1\/produtos\/[0-9a-f-]{36}\/embalagens(\?|$)/, 1);
    await page.goto("/orcamentos/novo?completo=1");
    await escolherCliente(page, "Cliente Erro", /Cliente Erro Embalagem/);
    await continuar(page); // pedido em passos: os itens ficam no passo 2
    const nomeBusca = "Buscar produto por nome, código ou leitor";
    await escolherOpcaoToque(page, toque, nomeBusca, "Arroz", /Arroz 5 kg/);
    await expect(page.getByLabel("Quantidade de Arroz 5 kg")).toBeVisible();
    // na célula estreita, só o «Tentar de novo» com a mensagem no rótulo; nunca a faixa larga
    const aviso = page.getByRole("button", { name: "Não foi possível carregar as embalagens. Tentar novamente" });
    await expect(aviso).toBeVisible();
    await expect(aviso).toHaveAttribute("title", "Não foi possível carregar as embalagens.");
    await expect(page.getByRole("alert").filter({ hasText: "Não foi possível carregar as embalagens" })).toHaveCount(0);
    await verificaNaTela(aviso, "aviso das embalagens");
    if (toque) conferirAlturaDeToque((await aviso.boundingBox())?.height ?? 0);
    await aviso.click();
    // o produto não tem embalagem: depois de carregar, nada aparece na célula (como antes)
    await expect(aviso).toHaveCount(0);
    await expect(page.getByTestId("unidade-da-linha")).toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  await test.step("promoções: sem rede", () => conferirErroSemRede(page, CASOS.find((x) => x.nome === "promoções")!));
});
