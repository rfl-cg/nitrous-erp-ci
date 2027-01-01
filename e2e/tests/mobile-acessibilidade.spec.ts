import AxeBuilder from "@axe-core/playwright";
import { empresaPorApi } from "./helpers/api-empresa";
import { convidarEAceitarContador } from "./helpers/contador";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { semEsqueleto } from "./helpers/esperas";
import { perfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { ctxDe, cruzaMinimo, esperaAvisos } from "./helpers/notificacoes";
import { criarPedidoPublico } from "./helpers/pedido-publico";
import { aplicarTema } from "./helpers/layout";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { ehCelular } from "./helpers/navegacao";
import { parteDoMontador } from "./helpers/relatorios";

// Varredura de acessibilidade (axe-core, WCAG 2.0/2.1 A e AA) nas telas principais, nos temas claro e escuro. Só reprova violação
// «serious» ou «critical». Roda no computador e no celular (um perfil de toque basta; os outros só mudam a largura).
// Violações aceitas ficam em ACEITAS, cada uma com o motivo; o que não está lá reprova.
// `preparar` leva a tela ao estado a varrer (ex.: passos antes do editor), depois do h1 e antes do axe.
type Tela = { nome: string; rota: string; preparar?: (page: Page) => Promise<void> };
const TELAS: Tela[] = [
  { nome: "painel", rota: "/" },
  { nome: "vendas: lista", rota: "/vendas" },
  { nome: "vendas: formulário", rota: "/vendas/novo?completo=1" },
  { nome: "clientes", rota: "/cadastros/clientes" },
  { nome: "itens", rota: "/itens" },
  { nome: "financeiro", rota: "/financeiro" },
  { nome: "fiscal: notas", rota: "/fiscal" },
  { nome: "estoque", rota: "/estoque" },
  { nome: "configurações", rota: "/configuracoes" },
  { nome: "agenda", rota: "/agenda" },
  { nome: "canais", rota: "/canais" },
];
// Telas de uso diário que ficaram de fora da primeira varredura (TEST-14). Rodam num segundo teste, com a própria conta, para não estourar o tempo.
const TELAS_2: Tela[] = [
  { nome: "relatórios", rota: "/relatorios" },
  { nome: "relatórios personalizados", rota: "/relatorios/personalizados" },
  {
    nome: "relatório personalizado: editor", rota: "/relatorios/personalizados/novo",
    // a rota abre o seletor de fonte; o editor (com os seletores «Agrupar por») só aparece depois de escolher a fonte
    preparar: async (page) => {
      await page.getByTestId("fonte-contas-a-receber").click();
      await page.getByTestId("fonte-continuar").click();
      await parteDoMontador(page, "agrupar");
      await expect(page.getByTestId("pers-agrupar-1")).toBeVisible({ timeout: 30_000 });
    },
  },
  {
    nome: "promoção por grupo: formulário", rota: "/itens/promocoes",
    // «Nova promoção» com escopo «Grupo»: o seletor «Adicionar grupo» só existe nesse escopo e precisa de nome acessível (select-name)
    preparar: async (page) => {
      await page.getByTestId("nova-promocao").click();
      await page.getByLabel("Vale para").selectOption("grupo");
      await expect(page.getByLabel("Adicionar grupo à promoção")).toBeVisible({ timeout: 30_000 });
    },
  },
  { nome: "campanhas", rota: "/marketing/campanhas" },
  { nome: "entregas", rota: "/vendas/entregas" },
  { nome: "funcionários", rota: "/cadastros/funcionarios" },
  { nome: "NFS-e", rota: "/fiscal/nfse" },
  { nome: "boletos", rota: "/financeiro/boletos" },
  { nome: "fluxo de caixa", rota: "/financeiro/fluxo-de-caixa" },
  { nome: "movimentações de estoque", rota: "/estoque/movimentacoes" },
  { nome: "comissões", rota: "/vendas/comissoes" },
  { nome: "grupos de acesso", rota: "/configuracoes/grupos" },
  { nome: "preços dos concorrentes", rota: "/itens/precos-concorrentes" },
];
// A11Y-12: mais 12 telas de uso diário (lista, filtros, formulário). Todas abrem com a conta recém-criada (sem dado de preparo; a lista fica no estado vazio).
// Sobraram por falta de vaga nesta lista de 12 (não por pedirem preparo): /configuracoes/condicoes-pagamento e /notificacoes (ver TELAS_4).
const TELAS_3: Tela[] = [
  { nome: "lotes a vencer", rota: "/estoque/lotes" },
  { nome: "contagens", rota: "/estoque/contagens" },
  { nome: "transferências", rota: "/estoque/transferencias" },
  { nome: "devoluções", rota: "/vendas/devolucoes" },
  { nome: "garantia", rota: "/vendas/garantia" },
  { nome: "vale-compras", rota: "/vendas/vale-compras" },
  { nome: "conciliação bancária", rota: "/financeiro/conciliacao" },
  { nome: "DRE", rota: "/financeiro/dre" },
  { nome: "cheques", rota: "/financeiro/cheques" },
  { nome: "notas de compras", rota: "/fiscal/notas-compras" },
  { nome: "segurança", rota: "/configuracoes/seguranca" },
  { nome: "chaves de API", rota: "/configuracoes/chaves-api" },
];
// A11Y-15: as duas telas que sobraram do TELAS_3. Diferente das outras, só mostram a tabela (condições) e as seções por dia (avisos) quando existe
// dado: o teste prepara, pela API da conta criada, uma condição de pagamento (2 parcelas) e um aviso (estoque que cruza o mínimo), senão o axe lê o estado vazio.
// Estas telas mostram um `Spinner` (não o esqueleto que o `semEsqueleto` espera) enquanto a consulta não volta: o `preparar` de cada uma espera a linha de dados.
const TELAS_4: Tela[] = [
  {
    nome: "condições de pagamento: lista", rota: "/configuracoes/condicoes-pagamento",
    preparar: async (page) => { await expect(page.getByTestId("condicao-linha")).toHaveCount(1, { timeout: 30_000 }); },
  },
  {
    nome: "condições de pagamento: formulário", rota: "/configuracoes/condicoes-pagamento/nova",
    // a simulação ao vivo (parcelas do rascunho) chega depois de a página abrir
    preparar: async (page) => { await expect(page.getByTestId("simulacao-parcela").first()).toBeVisible({ timeout: 30_000 }); },
  },
  {
    nome: "notificações", rota: "/notificacoes",
    preparar: async (page) => { await expect(page.getByTestId("notif-aviso")).toHaveCount(1, { timeout: 30_000 }); },
  },
  {
    nome: "notificações: preferências", rota: "/notificacoes/preferencias",
    // o botão «Salvar preferências» só existe depois de as preferências chegarem
    preparar: async (page) => { await expect(page.getByTestId("pref-salvar")).toBeVisible({ timeout: 30_000 }); },
  },
];

/**
 * Aceito por ora, com motivo (regra 11: só tokens existentes, sem mudar a aparência): texto branco sobre o laranja do botão primário
 * (--accent #e5500f no claro, 3,82:1; #ee5d22 no escuro, 3,37:1; AA pede 4,5:1). Corrigir exige escurecer o --accent: decisão do Rafael
 * (listada em PENDENCIAS.md). Qualquer outro contraste continua reprovando.
 */
const ACENTO = /background color: #(e5500f|ee5d22)/;
// Também aceito: o número branco dos passos do Painel (.pn-step) sobre as cores de destaque de cada passo (teal, azul, violeta: 2,95 a 4:1).
const aceito = (regra: string, mensagem: string, alvo: string) => regra === "color-contrast" && (ACENTO.test(mensagem) || alvo.includes(".pn-step"));

// Espera as transições terminarem (troca de tema, entrada da página, hover): sem isso o axe lê cores a meio caminho (ex.: #e6591c) e acusa
// contraste falso. O conteúdo que chega por último (ex.: botões das ações) entra com fade depois: só segue com duas leituras seguidas sem animação.
async function quieta(page: Page) {
  await page.mouse.move(0, 0);
  // O pavio de um aviso pausado não resolve finished. Duas leituras estáveis conferem todas as animações em curso.
  let seguidas = 0;
  await expect(async () => {
    const vivas = await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running" && a.effect?.getComputedTiming().endTime !== Infinity).length);
    seguidas = vivas ? 0 : seguidas + 1;
    expect(seguidas, "animações em andamento").toBeGreaterThanOrEqual(2);
  }).toPass({ intervals: [250], timeout: 10_000 });
}

const SENHA_CONTA = "senha-forte-123";

async function criarConta(page: Page, info: TestInfo, prefixo: string) {
  const email = emailUnico(prefixo, info);
  await cadastrarEmpresa(page, "A11y E2E", email, { nome: "Admin A11y", senha: SENHA_CONTA });
  return email;
}

/** Visita cada tela nos temas claro e escuro, lê com o axe e devolve as violações graves (lista vazia = tudo certo). */
async function varrerTelas(page: Page, telas: Tela[]): Promise<string[]> {
  const achados: string[] = [];
  for (const tema of ["light", "dark"] as const) {
    for (const tela of telas) {
      await page.goto(tela.rota);
      const h1 = await page.getByRole("heading", { level: 1 }).first().waitFor({ timeout: 20_000 }).then(() => true, () => false);
      if (!h1) { achados.push(`${tela.nome} (${tema}): sem h1 em ${tela.rota}; texto: ${(await page.locator("body").innerText()).slice(0, 120).replace(/\s+/g, " ")}`); continue; }
      await tela.preparar?.(page);
      await aplicarTema(page, tema);
      await semEsqueleto(page); // a tela mostra o que veio do servidor antes de o axe ler (a `quieta` espera as animações)
      await quieta(page);
      const r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
      for (const v of r.violations) {
        if (v.impact !== "serious" && v.impact !== "critical") continue;
        const nos = v.nodes.filter((n) => !aceito(v.id, n.any[0]?.message ?? "", n.target.join(" ")));
        if (!nos.length) continue;
        // a mensagem do axe pode estar em any, all ou none (aria-allowed-attr fica em all); o trecho do HTML ajuda a achar o defeito
        const msg = (n: (typeof nos)[number]) => n.any[0]?.message ?? n.all[0]?.message ?? n.none[0]?.message ?? "";
        const alvos = nos.slice(0, 4).map((n) => `${n.target.join(" ")} [${msg(n)}] ${n.html.slice(0, 160)}`).join(" | ");
        achados.push(`${tela.nome} (${tema}): ${v.id} (${v.impact}) x${nos.length} ${alvos}`);
      }
    }
  }
  return achados;
}

async function varrer(page: Page, info: TestInfo, telas: Tela[], prefixo: string) {
  await criarConta(page, info, prefixo);
  expect(await varrerTelas(page, telas), "violações graves de acessibilidade").toEqual([]);
}

// Computador e um celular de 390 px ou mais bastam: os outros perfis de toque só mudam a largura (regra 12: pelo perfil, não pelo nome).
function pularSeRepetido(info: TestInfo) {
  const p = perfil(info);
  test.skip(p.toque && !(p.celular && p.largura >= 390), "um perfil de toque e o computador bastam");
}

test("telas principais sem violação grave de acessibilidade (axe), claro e escuro", async ({ page }, info) => {
  pularSeRepetido(info);
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await varrer(page, info, TELAS, "a11y");
});

test("telas de uso diário sem violação grave de acessibilidade (axe), claro e escuro", async ({ page }, info) => {
  pularSeRepetido(info);
  test.setTimeout(TEMPO.varredura);
  await varrer(page, info, TELAS_2, "a11y2");
});

test("telas de uso diário (3) sem violação grave de acessibilidade (axe), claro e escuro", async ({ page }, info) => {
  pularSeRepetido(info);
  test.setTimeout(TEMPO.varredura);
  await varrer(page, info, TELAS_3, "a11y3");
});

test("telas de uso diário (4) sem violação grave de acessibilidade (axe), claro e escuro", async ({ page }, info) => {
  pularSeRepetido(info);
  test.setTimeout(TEMPO.varredura);
  const email = await criarConta(page, info, "a11y4");
  const api = await apiLogada(page.request, email, { senha: SENHA_CONTA, verificarGet: true });
  await api.post("/financeiro/condicoes-pagamento", {
    nome: "Condição A11y 30/60",
    parcelas: [{ base: "emissao", dias: 30, percentual: "50" }, { base: "emissao", dias: 60, percentual: "50" }],
  });
  // o aviso nasce de uma saída que cruza o estoque mínimo (mesmo caminho dos specs do sino); o despachante entrega em segundo plano
  const c = await ctxDe(page.request, api.cabecalho);
  await cruzaMinimo(c, "Esponja A11y");
  await esperaAvisos(c, 1);
  expect(await varrerTelas(page, TELAS_4), "violações graves de acessibilidade").toEqual([]);
});

// A11Y-13: o Portal do contador (conta global, sessão própria, 2 etapas). A tela de entrada abre sem sessão de contador; a carteira e a empresa
// abrem com o contador logado. Na empresa, a aba SPED com a EFD Contribuições no estado mais cheio: «Receitas não tributadas» aberto e uma
// categoria do bloco F marcada (aparece o seletor «Natureza do crédito de …»).
const preparoEfdContribuicoes = async (page: Page) => {
  await page.getByTestId("aba-sped").click();
  await page.locator("summary", { hasText: "Receitas não tributadas" }).click();
  const blocoF = page.locator("details").filter({ hasText: "Despesas com direito a crédito (bloco F)" });
  await blocoF.locator("summary").click();
  await blocoF.getByRole("checkbox").first().check();
  await expect(page.getByRole("combobox", { name: /^Natureza do crédito de / })).toBeVisible({ timeout: 30_000 });
};

test("portal do contador sem violação grave de acessibilidade (axe), claro e escuro", async ({ page, request, browser }, info) => {
  pularSeRepetido(info);
  test.setTimeout(TEMPO.outro(420_000));
  const sufixo = `${Date.now().toString(36)}${info.project.name.replace(/\W/g, "")}`;
  const senha = SENHA_CONTA;
  const { email } = await empresaPorApi(request, { prefixo: "a11y.ct.dono", empresa: `A11y Contador ${sufixo}`, nome: "Dono A11y", senha, base }, info);
  const { ct, ctx, tenantId } = await convidarEAceitarContador(page, request, browser, info, { email, senha, emailContador: `a11y.ct.${sufixo}@nitrous.test` });
  try {
    const achados = [
      // sem sessão de contador (a página da empresa não tem uma): a tela de entrada não redireciona
      ...(await varrerTelas(page, [{ nome: "portal do contador: entrar", rota: "/contador/entrar" }])),
      ...(await varrerTelas(ct, [
        { nome: "portal do contador: carteira", rota: "/contador" },
        { nome: "portal do contador: EFD Contribuições", rota: `/contador/empresa/${tenantId}`, preparar: preparoEfdContribuicoes },
      ])),
    ];
    expect(achados, "violações graves de acessibilidade").toEqual([]);
  } finally {
    await ctx.close();
  }
});

// A11Y-14: as telas que uma pessoa de fora abre primeiro, sem entrar na conta: entrar, cadastro, «esqueci a senha», «redefinir senha» (sem
// token, que mostra «Link inválido», e com um token qualquer, que mostra o formulário), o pedido público com assinatura e item opcional
// (`/p/:token`) e o portal do cliente (`/portal/:token`). A variante «cadastro fechado» fica com o `cadastro-fechado.spec.ts`.
test("telas sem login sem violação grave de acessibilidade (axe), claro e escuro", async ({ page, request }, info) => {
  pularSeRepetido(info);
  test.setTimeout(TEMPO.varredura);
  const sufixo = `${Date.now().toString(36)}${info.project.name.replace(/\W/g, "")}`;
  const { api, cliente, pedido } = await criarPedidoPublico(request, `A11y Publico ${sufixo}`, `a11y.pub.${sufixo}@nitrous.test`, { assinatura: true, opcional: true });
  const portal = await api.post(`/clientes/${cliente.id}/portal`, { canal: "manual" }); // só cria o link: nada é enviado
  const achados = await varrerTelas(page, [
    { nome: "entrar", rota: "/login" },
    { nome: "cadastro", rota: "/cadastro" },
    { nome: "esqueci a senha", rota: "/esqueci-senha" },
    { nome: "redefinir senha sem token", rota: "/redefinir-senha" },
    { nome: "redefinir senha com token", rota: "/redefinir-senha?token=token-falso-a11y" },
    { nome: "pedido público (assinatura e opcional)", rota: `/p/${pedido.token}` },
    { nome: "portal do cliente", rota: new URL(portal.url).pathname },
  ]);
  expect(achados, "violações graves de acessibilidade").toEqual([]);
});

// A11Y-19: o campo com erro diz ao leitor de tela que está inválido (WCAG 3.3.1 e 4.1.2). O `Field` passa o erro por contexto ao `Input`, ao `Select`
// e ao `Textarea` (ui/ui.tsx), que põem `aria-invalid="true"` e `aria-describedby` apontando para o texto do erro, só quando há erro. O formulário
// vai vazio ao servidor (a recusa 422 traz o erro de campo) em três telas; o axe só varre a tela sem erro, por isso o passo existe.
const TELAS_COM_ERRO = [
  { nome: "cadastro de pessoa", rota: "/cadastros/clientes/novo?completo=1", salvar: "salvar", campo: "nome" },
  { nome: "lançamento", rota: "/financeiro/contas-a-pagar/novo", salvar: "salvar-lancamento", campo: "lanc-descricao" },
  { nome: "item", rota: "/itens/produtos/novo", salvar: "salvar", campo: "nome" },
];

test("campo com erro tem aria-invalid e aria-describedby apontando para o texto do erro; sem erro, nenhum dos dois", async ({ page }, info) => {
  pularSeRepetido(info);
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await criarConta(page, info, "a11y19");
  for (const tela of TELAS_COM_ERRO) {
    await test.step(tela.nome, async () => {
      await page.goto(tela.rota);
      const campo = page.getByTestId(tela.campo);
      await expect(campo).toBeVisible({ timeout: 30_000 });
      // sem erro: o atributo não existe (nem `="false"`)
      await expect(campo).not.toHaveAttribute("aria-invalid", /.*/);
      await expect(campo).not.toHaveAttribute("aria-describedby", /.*/);
      // CEL-04: no celular o botão do pé diz o que falta e não envia; «Salvar e novo», no fim da parte, leva o formulário vazio ao servidor
      if (tela.rota.startsWith("/cadastros/") && (await ehCelular(page))) await page.getByRole("button", { name: "Salvar e novo" }).click();
      else {
        const btSalvar = page.getByTestId(tela.salvar);
        await expect(btSalvar).not.toHaveAttribute("aria-disabled", "true");
        await btSalvar.click();
      }
      const erro = campo.locator("xpath=ancestor::label[contains(@class,'has-error')]").locator("small.err");
      await expect(erro).toBeVisible({ timeout: 30_000 });
      const textoDoErro = (await erro.innerText()).trim();
      expect(textoDoErro, "o erro tem texto").not.toBe("");
      await expect(campo).toHaveAttribute("aria-invalid", "true");
      const ids = ((await campo.getAttribute("aria-describedby")) ?? "").split(/\s+/).filter(Boolean);
      expect(ids, "aria-describedby aponta para o erro").toContain(await erro.getAttribute("id"));
      for (const id of ids) {
        const alvo = page.locator(`[id="${id}"]`);
        await expect(alvo, `o id ${id} existe uma vez só`).toHaveCount(1);
      }
      await expect(page.locator(`[id="${(await erro.getAttribute("id"))!}"]`)).toHaveText(textoDoErro);
      const r = await new AxeBuilder({ page }).withRules(["aria-valid-attr-value", "aria-valid-attr", "aria-allowed-attr"]).analyze();
      expect(r.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`), "axe: atributos ARIA válidos").toEqual([]);
    });
  }
});
