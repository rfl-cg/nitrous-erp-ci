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

const recurso = (chave: string, titulo: string, grupo: string) => ({ chave, titulo, grupo, por_loja: false, depende: [], descricao: `Traz ${titulo.toLowerCase()}.` });
const RECURSOS = [
  recurso("clientes", "Clientes", "cadastros"),
  recurso("produtos", "Produtos", "cadastros"),
  recurso("fotos", "Fotos dos produtos", "cadastros"),
  recurso("contas_receber", "Contas a receber em aberto", "contas"),
  recurso("vendas", "Histórico de vendas", "historico"),
];
const TOTAIS: Record<string, number> = { clientes: 259, produtos: 508, fotos: 476, contas_receber: 967, vendas: 1234 };

const PREVIA = {
  recursos: [{ recurso: "contas_receber", titulo: "Contas a receber em aberto", total: 967, ja_migrados: 0, amostra: 100, criar: 100, atualizar: 0, ignorar: 0, aguardam: 0, com_erro: 0, erros: [] }],
  avisos: ["Nenhuma mensagem, cobrança ou aviso é disparado pela migração, nem para as contas que entram em aberto."],
  lojas_sem_mapa: [],
  problemas: [
    { tipo: "sem_ncm", titulo: "Produto sem NCM", loja_gc: "10", externo_id: "400", ref: "Água Mineral Sem Gás 500 ml Garrafa Retornável Caixa com Vinte e Quatro", detalhe: "A nota fiscal vai pedir o NCM" },
    { tipo: "sem_ncm", titulo: "Produto sem NCM", loja_gc: "10", externo_id: "401", ref: "Suco de Uva", detalhe: "A nota fiscal vai pedir o NCM" },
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


// Throwaway review probe (gestaoclick-63): worst-case data, screenshots in both themes. Fails on purpose to upload the report.
test("probe63 screens", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxo * 3);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true, deviceScaleFactor: 1 } as never);
  const page = await context.newPage();
  await cadastrarEmpresa(page, "Empresa P63", emailUnico("p63", testInfo), { nome: "Admin P63" });
  const json = (route: Route, corpo: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(corpo) });
  const longo = "Distribuidora de Bebidas e Alimentos Nordeste Atacadista Ltda ME";
  const revisao = Array.from({ length: 140 }, (_, i) => ({ externo_id: String(i + 1), recurso: i % 3 === 2 ? "contas_pagar" : "contas_receber", loja_gc: "10", ref: i === 0 ? "R0 Venda de balcão número 123456 parcela 12" : `R${i} Venda a prazo`, pessoa: i === 0 ? longo : i === 1 ? "" : "Cliente de Teste " + i, vencimento: "2026-10-05", valor: i === 0 ? "123456789.99" : "100.00", dias_atraso: i === 1 ? 1 : 82 }));
  const faixas = PREVIA.contas.resumo[0].faixas.map((f) => ({ ...f, quantidade: 509, valor: "1234567.89" }));
  const previa = { ...PREVIA,
    recursos: ["Clientes", "Contas a receber em aberto", "Recebimentos quitados (só consulta)"].map((t, i) => ({ recurso: "clientes" + i, titulo: t, total: 967, ja_migrados: 508, amostra: 100, criar: 100, atualizar: 100, ignorar: 0, aguardam: 100, com_erro: 100, erros: [{ ref: longo, mensagem: "O telefone passa de 30 caracteres." }] })),
    lojas_sem_mapa: [{ id: "20", nome: longo }],
    contas: { ...PREVIA.contas, formas_sem_par: [longo, "Fiado"], resumo: [["contas_receber", "10", "Luxus Comércio de Artigos para Festas"], ["contas_receber", "20", longo], ["contas_pagar", "10", "Luxus"], ["contas_pagar", "20", "RDM"]].map(([recurso, loja_gc, loja_nome]) => ({ recurso, loja_gc, loja_nome, entram: 284, valor_entram: "154321.99", so_historico: 793, valor_historico: "987654.32", faixas })), revisao } };
  Object.assign(previa, { status: "pronta", id: "0198a000-0000-7000-8000-000000000001", progresso: [], mensagem: "", escolha: { recursos: ["clientes", "contas_receber"], mapa_lojas: {}, opcoes: {} } });
  const progresso = ["Clientes", "Contas a receber em aberto"].map((t, i) => ({ recurso: "r" + i, titulo: t, status: i ? "executando" : "concluido", total: 967, lidos: 960, criados: 508, atualizados: 125, ignorados: 259, historico: 793, avisos: 73, erros: 43 }));
  const exec = { id: "0198a000-0000-7000-8000-000000000002", status: "interrompida", recursos: [], mapa_lojas: {}, opcoes: {}, progresso, mensagem: "O GestãoClick limitou as requisições. Retome mais tarde: a migração continua de onde parou.", cancelando: false, qtd_erros: 43, erros: [], criado_por_nome: "Admin", criado_em: agora, atualizado_em: agora, concluido_em: null };
  await page.route("**/migracao-gestaoclick/api/**", async (route) => {
    const url = new URL(route.request().url());
    const caminho = url.pathname.slice(url.pathname.indexOf("/migracao-gestaoclick/api") + "/migracao-gestaoclick/api".length);
    if (caminho === "/conexao") return json(route, { configurada: true, final_access: "AbCd", testado_em: agora, teste_ok: true, teste_mensagem: "Conectado: 2 loja(s) no GestãoClick.", lojas_gc: [{ id: "10", nome: "Luxus" }, { id: "20", nome: longo }], mapa_lojas: {}, atualizado_em: agora });
    if (caminho === "/recursos") return json(route, RECURSOS);
    if (caminho === "/contagens") return json(route, { totais: (url.searchParams.get("recursos") ?? "").split(",").map((c) => ({ recurso: c, total: c === "fotos" ? 0 : 967, parcial: c === "vendas" })) });
    if (caminho === "/previa") return json(route, previa);
    if (caminho === "/execucoes") return json(route, [exec]);
    return route.fallback();
  });
  const tamanhos = toque ? [page.viewportSize()!] : [{ width: 1920, height: 1080 }, { width: 1366, height: 768 }];
  await page.goto("/configuracoes/migracao-gestaoclick?aba=api");
  await expect(page.getByTestId("gc-recurso-clientes")).toBeVisible({ timeout: 30_000 });
  await page.getByTestId("gc-recurso-clientes").check();
  await page.getByTestId("gc-recurso-contas_receber").check();
  await page.getByTestId("gc-previa").click();
  await expect(page.getByTestId("gc-contas")).toBeVisible();
  await page.getByTestId("gc-revisao-contas_receber").locator("summary").click();
  await page.getByTestId("gc-revisao-contas_receber").locator("summary").click();
  const achados: string[] = [];
  for (const t of tamanhos) {
    await page.setViewportSize(t);
    try { await verificaLayout(page, toque ? { formularios: true } : { navegacao: ".nao-existe-no-desktop" }); } catch (e) { achados.push(`${t.width}: ${String(e).slice(0, 600)}`); }
    const fora = await page.evaluate(() => Array.from(document.querySelectorAll<HTMLElement>(".gc-api *")).filter((el) => { const r = el.getBoundingClientRect(); return r.width > 0 && (r.right > window.innerWidth + 1 || (el.scrollWidth > el.clientWidth + 1 && getComputedStyle(el).overflowX === "visible")); }).slice(0, 8).map((el) => `${el.tagName}.${el.className} ${(el.textContent ?? "").slice(0, 40)}`));
    if (fora.length) achados.push(`${t.width} overflow: ${fora.join(" | ")}`);
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      await page.setViewportSize({ width: t.width, height: 4200 });
      await page.locator("#gc-conexao").evaluate((e) => e.scrollIntoView({ block: "start" }));
      await testInfo.attach(`${testInfo.project.name}-${t.width}-${tema}`, { body: await page.screenshot({ type: "jpeg", quality: 60 }), contentType: "image/jpeg" });
      await page.setViewportSize(t);
    }
  }
  await context.close();
  expect(achados.join("\n") + " [probe done]", "probe63 layout").toBe("");
});
