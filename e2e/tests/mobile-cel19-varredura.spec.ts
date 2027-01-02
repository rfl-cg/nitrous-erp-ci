import { expect, test, type Page, type TestInfo } from "@playwright/test";
// A lista de telas é a do próprio menu: tela nova no menu entra na varredura sozinha.
import { itensDe, modulos } from "../../apps/web/src/shell/modules";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { assentar } from "./helpers/esperas";
import { confereRota, vigiarConsole, type RotaFumaca } from "./helpers/fumaca";
import { aplicarTema, verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { TEMPO } from "./helpers/tempos";

// CEL-19: todas as telas do menu abertas no celular (390 px no perfil «celular», 360 px no «celular-pequeno»), claro e escuro, com
// dados: abrem, têm título, sem aviso de falha, sem rolagem lateral, sem texto cortado em botão e com os alvos de toque da casca.

const run = Date.now().toString(36);
// data fixa: a varredura não depende do dia em que roda
const DIA = "2026-01-05";

const telas = modulos.flatMap((m) =>
  (m.grupos ? itensDe(m) : m.to ? [{ label: m.label, to: m.to, search: undefined }] : []).map((s) => ({
    nome: `${m.label} › ${s.label}`,
    caminho: s.search ? `${s.to}?${new URLSearchParams(s.search)}` : s.to,
  })),
);

const POR_PARTE = 15;
const partes = Array.from({ length: Math.ceil(telas.length / POR_PARTE) }, (_, i) => telas.slice(i * POR_PARTE, (i + 1) * POR_PARTE));

const CASCA = ".cel-barra, .cel-topo, .cp-top, .top";
const FALHA = /Não foi possível (carregar|abrir)|Algo deu errado|Erro inesperado|Página não encontrada/;

/** Uma empresa com nomes longos e valores grandes, para as listas não saírem vazias. */
async function preparar(request: Parameters<typeof empresaPorApi>[0], info: TestInfo) {
  const api = await empresaPorApi(request, { prefixo: "varre", empresa: `Distribuidora Comercial Varredura do Nordeste ${run}`, nome: "Administradora Maria Aparecida de Vasconcelos", base }, info);
  const enviar = (m: "POST" | "PUT", p: string, data: unknown) => api.chamar(m, p, data);
  const lojaId = (await api.get("/lojas"))[0].id as string;
  const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const longo = "Refrigerante Sabor Guaraná Tradicional Embalagem Retornável 2 Litros Fardo com Seis";
  const produto = await enviar("POST", "/produtos", { nome: longo, custo: "900000,00", precos: [{ tabela_id: tabela, valor: "1234567.89" }], lojas: [{ loja_id: lojaId, atual: "500" }] });
  await enviar("POST", "/servicos", { nome: "Instalação e manutenção preventiva de equipamentos de refrigeração", valor_venda: "1500", lojas: [{ loja_id: lojaId }] });
  const cliente = await enviar("POST", "/clientes", { tipo_pessoa: "PF", nome: "Mercadinho e Conveniência São Francisco de Assis das Palmeiras", documento: "86288366757" });
  const fornecedor = await enviar("POST", "/fornecedores", { tipo_pessoa: "PJ", nome: "Indústria Brasileira de Bebidas e Alimentos Refrigerados Ltda" });
  await enviar("POST", "/transportadoras", { tipo_pessoa: "PJ", nome: "Transportadora Expresso Litoral Sul de Cargas Fracionadas" });
  const forma = ((await api.get("/formas-pagamento")) as { id: string }[])[0]!.id;
  await enviar("POST", "/vendas", { cliente_id: cliente.id, data: DIA, itens: [{ item_id: produto.id, quantidade: "1" }], parcelas: [{ vencimento: DIA, valor: "1234567,89", forma_id: forma }] });
  await enviar("POST", "/orcamentos", { cliente_id: cliente.id, data: DIA, itens: [{ item_id: produto.id, quantidade: "2" }] });
  await enviar("POST", "/financeiro/contas-bancarias", { nome: "Conta corrente principal da matriz", saldo_inicial: "1000000,00" });
  await enviar("POST", "/compras-servicos", { fornecedor_id: fornecedor.id, data_emissao: DIA, itens: [{ item_id: produto.id, quantidade: "1", custo_unit: "10" }] }).catch(() => undefined); // melhor-esforço: compra de serviço recusa produto em algumas regras; as listas de compras seguem cobertas pelas outras
  return api.email;
}

async function conferirTelas(page: Page, lista: typeof telas, toque: boolean) {
  const erros = vigiarConsole(page);
  const problemas: string[] = [];
  for (const t of lista) {
    const rota: RotaFumaca = { caminho: t.caminho, titulo: /\S/, nivel: null };
    try {
      problemas.push(...(await confereRota(page, rota, erros, toque ? 44 : 0)));
      await expect(page.locator("main").first()).not.toContainText(FALHA, { timeout: 1_000 });
      for (const tema of ["light", "dark"] as const) {
        await aplicarTema(page, tema);
        await assentar(page);
        await verificaLayout(page, { navegacao: CASCA });
      }
      await aplicarTema(page, "light");
    } catch (e) {
      problemas.push(`${t.nome} (${t.caminho}): ${String((e as Error).message).split("\n").slice(0, 14).join(" | ")}`);
      await aplicarTema(page, "light").catch(() => undefined); // melhor-esforço: a página pode ter quebrado; a falha já está anotada
    }
  }
  return problemas;
}

test("o menu tem todas as telas do desenho", () => {
  expect(telas.length).toBeGreaterThanOrEqual(118);
});

for (const [i, parte] of partes.entries()) {
  test(`varredura do menu no celular, parte ${i + 1} de ${partes.length}: de «${parte[0]!.nome}» a «${parte.at(-1)!.nome}»`, async ({ browser, request }, info) => {
    test.skip(!perfil(info).celular, "a varredura é do celular (390 e 360 px)");
    test.setTimeout(TEMPO.outro(300_000));
    const email = await preparar(request, info);
    const contexto = await contextoDoPerfil(browser, info);
    const page = await contexto.newPage();
    try {
      await entrar(page, email, { aguardarSaida: true });
      await fazerDepois(page);
      expect(await conferirTelas(page, parte, true), "telas do menu com problema").toEqual([]);
    } finally {
      await contexto.close();
    }
  });
}
