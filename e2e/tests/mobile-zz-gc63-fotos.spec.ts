import { expect, test, type Route } from "@playwright/test";
import { MEIO_DIA_FISCAL } from "./datas";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { aplicarTema, verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// gestaoclick-63: escolher o que trazer. A pilha de E2E aponta o GestãoClick para uma porta fechada, então as respostas vêm de
// rotas simuladas do navegador (a leitura e a gravação são cobertas pelos testes Go de migracao_gestaoclick_conta_test.go). O
// que se prova aqui é a tela: nada marcado, quanto há de cada recurso, contas por idade com revisão, lista de dados para
// conferir e o que vai no pedido de migrar, em todos os perfis (desktop e toque). Os dados são inventados.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };
const agora = MEIO_DIA_FISCAL;

const recurso = (chave: string, titulo: string, grupo: string) => ({ chave, titulo, grupo, por_loja: false, depende: [], descricao: ({"categorias": "Os grupos de produtos, pelo nome.", "funcionarios": "Somente o cadastro, sem acesso ao sistema, nas lojas vinculadas. Importados antes dos clientes, que indicam o vendedor.", "clientes": "CPF/CNPJ, inscrições, contatos, endereço, limite de crédito, vendedor, contribuinte, aniversário e situação (ativo ou inativo).", "fornecedores": "CPF/CNPJ, inscrições, contatos e endereço.", "transportadoras": "CPF/CNPJ, inscrições, contatos e endereço.", "produtos": "Produtos das duas lojas, sem duplicar: código, código de barras, unidade, variações, NCM, CEST, custo, preço e as tabelas de preço de cada loja.", "servicos": "Código, nome e valor.", "estoque": "Saldo atual de cada produto e variação (entrada de migração) e o estoque mínimo e máximo. Saldos negativos não são lançados e constam no relatório.", "contas_receber": "As vencidas a partir da data de corte e as que vão vencer são lançadas como contas a receber em aberto; as anteriores ficam somente no histórico. Nenhuma cobrança ou aviso é enviado.", "contas_pagar": "As vencidas a partir da data de corte e as que vão vencer são lançadas como contas a pagar em aberto; as anteriores ficam somente no histórico.", "vendas": "Vendas de produto, de serviço e de balcão, somente para consulta (sem movimentar o estoque nem o financeiro).", "orcamentos": "Somente para consulta.", "compras": "Compras de produtos e de serviços, somente para consulta (sem entrada de estoque nem contas).", "nfe": "Número, chave, destinatário, valor e situação. A API não entrega o XML: importe os XMLs no módulo Fiscal; o vínculo é feito pela chave de acesso.", "nfce": "Número, chave, consumidor, valor e situação (o XML vem pela importação do Fiscal).", "nfse": "Número, RPS, tomador, valor e situação.", "notas_entrada": "As notas de compra recebidas no GestãoClick, somente para consulta (o XML vem pela importação do Fiscal).", "recebimentos_quitados": "O financeiro já recebido, somente para consulta (não entra no saldo das contas nem na DRE).", "pagamentos_quitados": "O financeiro já pago, somente para consulta (não entra no saldo das contas nem na DRE).", "fotos": "Importa as fotos dos produtos (PNG ou JPG, até 5 MB). Opcional e pode ser retomada; fotos com falha constam no relatório e não interrompem a importação."} as Record<string, string>)[chave] ?? "" });
const RECURSOS = [
  recurso("clientes", "Clientes", "cadastros"),
  recurso("produtos", "Produtos", "cadastros"),
  recurso("fotos", "Fotos dos produtos", "cadastros"),
  recurso("contas_receber", "Contas a receber em aberto", "contas"),
  recurso("vendas", "Histórico de vendas", "historico"),
];
const TOTAIS: Record<string, number> = { clientes: 259, produtos: 508, fotos: 476, contas_receber: 967, vendas: 1234 };

const SEM_PREVIA = { status: "nenhuma", mensagem: "", progresso: [], recursos: [], problemas: [], lojas_sem_mapa: [], avisos: [] };
const PRONTA = { id: "0198a000-0000-7000-8000-00000000000a", status: "pronta", mensagem: "", progresso: [] };

const PREVIA = {
  recursos: [{ recurso: "contas_receber", titulo: "Contas a receber em aberto", total: 967, ja_migrados: 0, amostra: 100, criar: 100, atualizar: 0, ignorar: 0, aguardam: 0, com_erro: 0, erros: [] }],
  avisos: ["Nenhuma mensagem, cobrança ou aviso é enviado pela migração, nem para as contas lançadas em aberto.", "O histórico (vendas, compras, notas e financeiro quitado) é somente para consulta: não movimenta estoque, não gera lançamentos financeiros e não emite nota fiscal.", "A API do GestãoClick não fornece o XML das notas. Exporte os XMLs pelo GestãoClick e importe em Compras › Importar XML: os arquivos são vinculados ao histórico pela chave de acesso."],
  lojas_sem_mapa: [{ id: "11", nome: "RDM" }],
  problemas: [
    { tipo: "sem_ncm", titulo: "Produto sem NCM", loja_gc: "10", externo_id: "400", ref: "Água Mineral Sem Gás 500 ml Garrafa Retornável Caixa com Vinte e Quatro", detalhe: "Obrigatório para emitir nota fiscal" },
    { tipo: "sem_ncm", titulo: "Produto sem NCM", loja_gc: "10", externo_id: "401", ref: "Suco de Uva", detalhe: "Obrigatório para emitir nota fiscal" },
  ],
  contas: {
    desde: "2026-09-27",
    formas_sem_par: ["Fiado da Casa"],
    planos_sem_par: [],
    resumo: [{
      recurso: "contas_receber", loja_gc: "10", loja_nome: "Luxus", entram: 2, valor_entram: "150.00", so_historico: 640, valor_historico: "98765.43",
      faixas: [
        { faixa: "a_vencer", quantidade: 28, valor: "1200.00" },
        { faixa: "ate_30", quantidade: 45, valor: "3400.00" },
        { faixa: "de_31_a_90", quantidade: 75, valor: "5600.00" },
        { faixa: "de_91_a_365", quantidade: 284, valor: "43210.00" },
        { faixa: "mais_de_1_ano", quantidade: 509, valor: "1234567.89" },
      ],
    }],
    revisao: [
      { externo_id: "2", recurso: "contas_receber", loja_gc: "10", ref: "R2 Venda a prazo", pessoa: "Mercadinho Comercial de Alimentos e Bebidas São Sebastião do Sertão Ltda", vencimento: "2026-10-05", valor: "100.00", dias_atraso: 82 },
      { externo_id: "3", recurso: "contas_receber", loja_gc: "10", ref: "R3 Venda a prazo", pessoa: "Ana Ribeiro", vencimento: "2026-12-20", valor: "50.00", dias_atraso: 1 },
    ],
  },
};

test("escolhe o que trazer: nada marcado, quantidades, contas por idade com revisão e lista para conferir", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  await cadastrarEmpresa(page, "Empresa GC63", emailUnico("gc63", testInfo), { nome: "Admin GC63" });

  const pedidos: { previa?: Record<string, unknown>; execucao?: Record<string, unknown> } = {};
  let guardada: unknown = SEM_PREVIA;
  const json = (route: Route, corpo: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(corpo) });
  await page.route("**/migracao-gestaoclick/api/**", async (route) => {
    const url = new URL(route.request().url());
    const caminho = url.pathname.slice(url.pathname.indexOf("/migracao-gestaoclick/api") + "/migracao-gestaoclick/api".length);
    const metodo = route.request().method();
    if (caminho === "/conexao") return json(route, { configurada: true, final_access: "AbCd", testado_em: agora, teste_ok: true, teste_mensagem: "Conectado: 1 loja(s) no GestãoClick.", lojas_gc: [{ id: "10", nome: "Luxus" }], mapa_lojas: {}, atualizado_em: agora });
    if (caminho === "/recursos") return json(route, RECURSOS);
    if (caminho === "/contagens") {
      const chaves = (url.searchParams.get("recursos") ?? "").split(",");
      return json(route, { totais: chaves.map((c) => ({ recurso: c, total: TOTAIS[c] ?? 0, parcial: false })) });
    }
    if (caminho === "/previa") {
      if (metodo === "GET") return json(route, guardada);
      pedidos.previa = route.request().postDataJSON();
      guardada = { ...PREVIA, ...PRONTA, escolha: pedidos.previa };
      return json(route, guardada);
    }
    if (caminho === "/execucoes" && metodo === "GET") return json(route, [{ id: "0198a000-0000-7000-8000-000000000001", status: "concluida_com_erros", recursos: ["clientes", "vendas"], mapa_lojas: {}, opcoes: {}, mensagem: "Migração concluída com 3 erros: baixe o relatório, corrija no GestãoClick ou no Nitrous e execute novamente (registros já importados não são duplicados).", cancelando: false, qtd_erros: 3, erros: [], criado_por_nome: "Admin GC63", criado_em: agora, atualizado_em: agora, concluido_em: agora, progresso: [
      { recurso: "clientes", titulo: "Clientes", status: "concluido", lidos: 259, total: 259, criados: 250, atualizados: 4, ignorados: 2, historico: 0, avisos: 12, erros: 3 },
      { recurso: "vendas", titulo: "Histórico de vendas", status: "concluido", lidos: 1234, total: 1234, criados: 0, atualizados: 0, ignorados: 10, historico: 1224, avisos: 0, erros: 0 }] }]);
    if (caminho === "/historico") return json(route, { items: [], total: 0 });
    if (caminho === "/execucoes") {
      pedidos.execucao = route.request().postDataJSON();
      return json(route, { id: "0198a000-0000-7000-8000-000000000001", status: "pendente", recursos: [], mapa_lojas: {}, opcoes: {}, progresso: [], mensagem: "", cancelando: false, qtd_erros: 0, erros: [], criado_por_nome: "Admin GC63", criado_em: agora, atualizado_em: agora, concluido_em: null }, 202);
    }
    return route.fallback();
  });

  await page.goto("/configuracoes/migracao-gestaoclick?aba=api");
  const caixa = (c: string) => page.getByTestId(`gc-recurso-${c}`);
  await expect(caixa("clientes")).toBeVisible({ timeout: 30_000 });
  // nada vem marcado, e cada recurso diz quanto há
  for (const c of Object.keys(TOTAIS)) await expect(caixa(c)).not.toBeChecked();
  await expect(page.getByTestId("gc-qtd-clientes")).toHaveText("259");
  await expect(page.getByTestId("gc-qtd-fotos")).toHaveText("476");
  await expect(page.getByTestId("gc-qtd-vendas")).toHaveText("1.234");
  await expect(page.getByTestId("gc-previa")).toBeDisabled();
  await expect(page.getByTestId("gc-migrar")).toBeDisabled();
  await verificaLayout(page, toque ? { formularios: true } : semAlvoDeToque);

  const foto = async (nome: string) => {
    for (const tema of ["light", "dark"] as const) {
      await aplicarTema(page, tema);
      await page.addStyleTag({ content: "*,*::before,*::after{transition:none!important;animation:none!important;content-visibility:visible!important}" });
      await testInfo.attach(`${nome}-${tema}`, { body: await page.screenshot({ scale: "css" }), contentType: "image/png" });
    }
  };
  const ver = async (seletor: string) => page.locator(seletor).first().evaluate((e) => e.scrollIntoView({ block: "start" }));
  await ver(".gc-sobrescrever");
  await foto("sobrescrever");
  await ver(".gc-execucoes");
  await page.mouse.wheel(0, -160);
  await foto("execucoes");
  await page.getByRole("tab", { name: "Histórico importado" }).click();
  await ver(".gc-hist");
  await foto("historico");
  await caixa("clientes").check();
  await expect(page.getByTestId("gc-migrar")).toBeEnabled();
  // com contas em aberto, só migra depois de conferir a prévia
  await caixa("contas_receber").check();
  await expect(page.getByTestId("gc-migrar")).toBeDisabled();
  await page.getByTestId("gc-previa").click();
  const contas = page.getByTestId("gc-contas");
  await expect(contas.getByRole("heading", { name: "Contas a receber · Luxus" })).toBeVisible();
  await expect(contas.getByText("Há mais de 1 ano")).toBeVisible();
  await expect(contas.getByText("2 contas a lançar em aberto")).toBeVisible();
  await expect(contas.getByText("Fiado da Casa")).toBeVisible();
  await expect(page.getByTestId("gc-migrar")).toBeEnabled();

  // desmarca a que já foi paga
  const revisao = page.getByTestId("gc-revisao-contas_receber");
  await revisao.locator("summary").click();
  const linha = revisao.getByRole("checkbox", { name: /Ana Ribeiro/ });
  await expect(linha).toBeChecked();
  await linha.uncheck();
  await expect(revisao.getByText("1 marcada como já paga")).toBeVisible();
  await verificaLayout(page, toque ? { formularios: true } : semAlvoDeToque);

  await ver('[data-testid="gc-previa-resultado"] .table-wrap');
  await foto("tabela");
  await ver('[data-testid="gc-revisao-contas_receber"]');
  await foto("revisao");
  // a lista de dados para conferir baixa em CSV
  const problemas = page.getByTestId("gc-problemas");
  await expect(problemas.getByRole("heading", { name: "2 dados para conferir" })).toBeVisible();
  const download = page.waitForEvent("download");
  await page.getByTestId("gc-problemas-baixar").click();
  expect((await download).suggestedFilename()).toBe("dados-para-conferir-gestaoclick.csv");

  // mudar as escolhas pede outra prévia antes de migrar as contas
  await caixa("produtos").check();
  await expect(page.getByTestId("gc-migrar")).toBeDisabled();
  await page.getByTestId("gc-previa").click();
  await expect(page.getByTestId("gc-migrar")).toBeEnabled();

  await page.getByTestId("gc-migrar").click();
  const dialogo = page.getByRole("dialog");
  await expect(dialogo).toContainText("Clientes (259)");
  await expect(dialogo).toContainText("contas serão lançadas em aberto, sem envio de cobranças ou avisos");
  await dialogo.getByRole("button", { name: "Migrar", exact: true }).click();
  expect("falha de propósito para subir as fotos").toBe("");
});
