// ROB-21: formulário longo com algo digitado e não salvo pergunta antes de sair («Sair sem salvar?»): troca de rota, voltar do navegador
// (o gesto de voltar do Android) e F5/fechar a aba. «Continuar editando» mantém tudo; «Sair sem salvar» sai; tela sem toque e salvar não perguntam.
import { expect, test, type Page } from "@playwright/test";
import { conferirAlturaDeToque, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { deitarCelular, irPara } from "./helpers/navegacao";
import { botaoSalvarCadastro } from "./helpers/cadastro";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

type Caso = {
  nome: string;
  lista: string;
  novo: string;
  /** CEL-05: no celular o «Novo» abre o fluxo do app de campo; o formulário é o deste endereço. */
  estreito?: string;
  abrir?: (p: Page) => Promise<void>; // depois de clicar em «Novo», até o formulário que se quer testar
  digitar: (p: Page) => Promise<void>;
  campo: (p: Page) => ReturnType<Page["locator"]>;
  valor: string;
  /** Valor alternativo no celular quando o campo visível na primeira etapa muda (CEL-10). */
  valorCelular?: string;
  voltar?: (p: Page) => ReturnType<Page["locator"]>; // o link de voltar da tela (padrão: a seta «a.back» do alto)
};

const casos: Caso[] = [
  {
    nome: "cadastro completo",
    lista: "/cadastros/clientes",
    novo: "/cadastros/clientes/novo",
    abrir: async (p) => {
      await p.getByRole("button", { name: "Ver formulário completo" }).locator("visible=true").first().click();
      await expect(botaoSalvarCadastro(p)).toBeVisible();
    },
    // CEL-04: no celular o voltar do cadastro é o botão do topo
    voltar: (p) => p.locator("a.back:visible").or(p.locator(".cad-cel").getByRole("button", { name: "Voltar", exact: true })),
    digitar: (p) => p.getByTestId("nome").fill("Cliente Sair Sem Salvar"),
    campo: (p) => p.getByTestId("nome"),
    valor: "Cliente Sair Sem Salvar",
  },
  {
    nome: "produto",
    lista: "/itens/produtos",
    novo: "/itens/produtos/novo",
    // CEL-09B: no celular o voltar do cadastro é o botão do topo
    voltar: (p) => p.locator("a.back:visible").or(p.locator(".itf-cel").getByRole("button", { name: "Voltar", exact: true })),
    digitar: (p) => p.getByTestId("nome").fill("Produto Sair Sem Salvar"),
    campo: (p) => p.getByTestId("nome"),
    valor: "Produto Sair Sem Salvar",
  },
  {
    nome: "lançamento",
    lista: "/financeiro/contas-a-pagar",
    novo: "/financeiro/contas-a-pagar/novo",
    // CEL-13A: no celular o voltar da nova conta é o botão do topo
    voltar: (p) => p.locator("a.back:visible").or(p.locator(".fin-cel").getByRole("button", { name: "Voltar", exact: true })),
    digitar: (p) => p.getByTestId("lanc-descricao").fill("Conta Sair Sem Salvar"),
    campo: (p) => p.getByTestId("lanc-descricao"),
    valor: "Conta Sair Sem Salvar",
  },
  {
    nome: "compra",
    lista: "/estoque/compras-produtos",
    novo: "/estoque/compras-produtos/nova",
    voltar: (p) => (p.viewportSize()!.width < 768 ? p.getByRole("button", { name: "Voltar", exact: true }) : p.locator("a.back:visible")),
    digitar: (p) => p.getByLabel("Número da NF-e").fill("98765"),
    campo: (p) => p.getByLabel("Número da NF-e"),
    valor: "98765",
  },
  {
    nome: "orçamento",
    lista: "/orcamentos",
    novo: "/orcamentos/novo",
    estreito: "/orcamentos/novo?completo=1",
    // campo de texto livre dos dados do orçamento (abertos em todos os tamanhos); o cliente vira botão no toque
    digitar: (p) => p.getByLabel("Aos cuidados de", { exact: true }).fill("Sair Sem Salvar"),
    campo: (p) => p.getByLabel("Aos cuidados de", { exact: true }),
    valor: "Sair Sem Salvar",
  },
];

const aviso = (p: Page) => p.getByRole("button", { name: "Continuar editando", exact: true });
const sair = (p: Page) => p.getByRole("button", { name: "Sair sem salvar", exact: true }); // exato: o nome da empresa (botão da loja) não pode casar

async function abrirNovo(p: Page, c: Caso) {
  await p.goto(c.lista);
  if (c.estreito && p.viewportSize()!.width < 768) {
    await expect(p.getByRole("heading", { level: 1 }).first()).toBeVisible(); // a lista montou antes da troca de rota
    // a entrada leva a posição no histórico, como a navegação do app: é por ela que o «voltar» do navegador é reconhecido
    await p.evaluate((url) => {
      history.pushState({ ...history.state, __TSR_index: ((history.state?.__TSR_index as number) ?? 0) + 1, __TSR_key: "e2e", key: "e2e" }, "", url);
      dispatchEvent(new PopStateEvent("popstate"));
    }, c.estreito);
  } else await p.locator(`a[href="${c.novo}"]:visible`).first().click(); // navegação do app: a lista fica no histórico
  if (c.abrir) await c.abrir(p);
}

const voltarDe = (p: Page, c: Caso) => (c.voltar ? c.voltar(p) : p.locator("a.back:visible")).first();

// Os três passos de um formulário: sem digitar não pergunta; trocar de rota e voltar do navegador perguntam, e «Continuar editando» não perde nada.
async function passosDoCaso(page: Page, c: Caso, celular: boolean) {
  await test.step(`${c.nome}: sem digitar não pergunta`, async () => {
    await abrirNovo(page, c);
    await voltarDe(page, c).click();
    await expect(page).toHaveURL(new RegExp(`${c.lista}$`));
    await expect(aviso(page)).toHaveCount(0);
  });

  await test.step(`${c.nome}: troca de rota`, async () => {
    await abrirNovo(page, c);
    await c.digitar(page);
    await voltarDe(page, c).click();
    await expect(aviso(page), `aviso em ${c.nome}`).toBeVisible();
    await expect(sair(page)).toBeVisible();
    if (celular) {
      const alvo = await aviso(page).boundingBox();
      conferirAlturaDeToque(alvo?.height ?? 0);
      await verificaNaTela(aviso(page), `aviso de saída (${c.nome})`);
    }
    await aviso(page).click(); // «Continuar editando»: nada se perde
    await expect(aviso(page)).toHaveCount(0);
    await expect(page).toHaveURL(new RegExp(`${c.novo.replace(/\//g, "\\/")}`));
    await expect(c.campo(page)).toHaveValue(celular && c.valorCelular ? c.valorCelular : c.valor);
    await voltarDe(page, c).click();
    await sair(page).click();
    await expect(page).toHaveURL(new RegExp(`${c.lista}$`));
  });

  await test.step(`${c.nome}: voltar do navegador`, async () => {
    await abrirNovo(page, c);
    await c.digitar(page);
    await page.goBack();
    await expect(aviso(page), `aviso ao voltar em ${c.nome}`).toBeVisible();
    await aviso(page).click();
    await expect(aviso(page)).toHaveCount(0);
    await expect(page).toHaveURL(new RegExp(`${c.novo.replace(/\//g, "\\/")}`)); // a barra de endereço volta para o formulário
    await expect(c.campo(page)).toHaveValue(celular && c.valorCelular ? c.valorCelular : c.valor);
    await page.goBack();
    await sair(page).click();
    await expect(page).toHaveURL(new RegExp(`${c.lista}$`));
  });
}

test("formulários longos: sair com algo digitado pergunta; salvar e tela sem toque não", async ({ page }, info) => {
  test.setTimeout(TEMPO.outro(540_000)); // cinco formulários × três passos; no toque e com a máquina carregada passa de 6 min
  const { celular, toque } = perfil(info);
  const email = emailUnico("rob21", info);
  await cadastrarEmpresa(page, "Empresa ROB21", email, { nome: "Admin Sair" });

  for (const c of casos) await passosDoCaso(page, c, celular);

  // no celular em pé o cadastro em partes não tem barra nem alto (CEL-04, CEL-09B): o outro módulo vem pelo menu com o aparelho
  // deitado, com a mesma pergunta e o mesmo histórico
  await test.step("menu (gaveta no toque, dock no computador) para outro módulo: pergunta, e o histórico não ganha entrada sobrando", async () => {
    const c = casos[1];
    const porEmPe = celular ? await deitarCelular(page) : undefined;
    await abrirNovo(page, c);
    await c.digitar(page);
    await irPara(page, toque, "Financeiro", "Contas a pagar");
    await expect(aviso(page), "aviso ao trocar de módulo pelo menu").toBeVisible();
    await aviso(page).click(); // «Continuar editando»
    await expect(aviso(page)).toHaveCount(0);
    await expect(page).toHaveURL(new RegExp(`${c.novo}$`));
    await expect(c.campo(page)).toHaveValue(c.valor);
    // um único voltar chega à lista (com a pergunta, porque segue sujo): a gaveta não deixou entrada órfã no histórico
    await page.goBack();
    await expect(aviso(page)).toBeVisible();
    await sair(page).click();
    await expect(page).toHaveURL(new RegExp(`${c.lista}$`));

    await abrirNovo(page, c);
    await c.digitar(page);
    await irPara(page, toque, "Financeiro", "Contas a pagar");
    await sair(page).click();
    await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar$/);
    await expect(aviso(page)).toHaveCount(0);
    await porEmPe?.();
  });

  await test.step("fechar a aba / F5 avisa pelo navegador e a tela sem toque deixa recarregar", async () => {
    const c = casos[1];
    await abrirNovo(page, c);
    await page.getByTestId("nome").click();
    await c.digitar(page);
    const dialogo = page.waitForEvent("dialog");
    await page.evaluate(() => setTimeout(() => location.reload(), 0));
    const d = await dialogo;
    expect(d.type()).toBe("beforeunload");
    await d.dismiss();
    await expect(page.getByTestId("nome")).toHaveValue(c.valor);
    await page.goto(c.lista); // sem a pergunta de «Sair sem salvar»: o F5 acima foi recusado e a página segue
  });

  await test.step("salvar não pergunta de novo", async () => {
    await abrirNovo(page, casos[0]);
    await casos[0].digitar(page);
    await botaoSalvarCadastro(page).click();
    await expect(page).toHaveURL(/\/cadastros\/clientes\/[0-9a-f-]{36}$/);
    await expect(aviso(page)).toHaveCount(0);
    await page.goBack();
    await expect(aviso(page)).toHaveCount(0);
  });
});

// ROB-56: os sete formulários de rota que ficaram de fora do ROB-21. Mesmos três passos de cada caso; as duas telas que salvam
// com poucos dados (funcionário e condição de pagamento) provam também que salvar e seguir não pergunta.
// CEL-12: no celular a transferência e o ajuste são formulários em tela cheia, e o voltar é o botão do topo (como na compra e na cotação)
const voltarDoFluxo = (p: Page) => (p.viewportSize()!.width < 768 ? p.getByRole("button", { name: "Voltar", exact: true }) : p.locator("a.back:visible"));
const casosRota: Caso[] = [
  { nome: "NFS-e", lista: "/fiscal/nfse", novo: "/fiscal/nfse/novo", voltar: voltarDoFluxo, digitar: (p) => p.getByTestId("nfse-numero").fill("4321"), campo: (p) => p.getByTestId("nfse-numero"), valor: "4321" },
  {
    nome: "cotação",
    lista: "/estoque/cotacoes",
    novo: "/estoque/cotacoes/nova",
    voltar: (p) => (p.viewportSize()!.width < 768 ? p.getByRole("button", { name: "Voltar", exact: true }) : p.locator("a.back:visible")),
    digitar: (p) => (p.viewportSize()!.width < 768 ? p.getByLabel("Prazo de recebimento").fill("2026-12-20") : p.getByLabel("Para o fornecedor").fill("Obs Sair Sem Salvar")),
    campo: (p) => (p.viewportSize()!.width < 768 ? p.getByLabel("Prazo de recebimento") : p.getByLabel("Para o fornecedor")),
    valor: "Obs Sair Sem Salvar",
    valorCelular: "2026-12-20",
  },
  { nome: "transferência", lista: "/estoque/transferencias", novo: "/estoque/transferencias/nova", voltar: voltarDoFluxo, digitar: (p) => p.getByLabel("Observações", { exact: true }).fill("Obs Sair Sem Salvar"), campo: (p) => p.getByLabel("Observações", { exact: true }), valor: "Obs Sair Sem Salvar" },
  { nome: "ajuste de estoque", lista: "/estoque/ajustes", novo: "/estoque/ajustes/novo", voltar: voltarDoFluxo, digitar: (p) => p.getByLabel("Observações", { exact: true }).fill("Obs Sair Sem Salvar"), campo: (p) => p.getByLabel("Observações", { exact: true }), valor: "Obs Sair Sem Salvar" },
  {
    nome: "devolução",
    lista: "/vendas/devolucoes",
    novo: "/vendas/devolucoes/nova",
    voltar: (p) => p.getByRole("link", { name: "Voltar à lista" }).or(p.locator(".cel-topo").getByRole("button", { name: "Voltar" })),
    digitar: (p) => p.getByTestId("numero-venda").fill("123"),
    campo: (p) => p.getByTestId("numero-venda"),
    valor: "123",
  },
  {
    nome: "funcionário",
    lista: "/cadastros/funcionarios",
    novo: "/cadastros/funcionarios/novo",
    abrir: async (p) => {
      await p.getByRole("button", { name: "Ver formulário completo" }).locator("visible=true").first().click();
      await expect(p.getByTestId("salvar")).toBeVisible();
    },
    digitar: (p) => p.getByTestId("func-nome").fill("Funcionario Sair Sem Salvar"),
    campo: (p) => p.getByTestId("func-nome"),
    valor: "Funcionario Sair Sem Salvar",
  },
  {
    nome: "condição de pagamento",
    lista: "/configuracoes/condicoes-pagamento",
    novo: "/configuracoes/condicoes-pagamento/nova",
    voltar: (p) => p.getByRole("link", { name: "Voltar", exact: true }),
    digitar: (p) => p.getByTestId("condicao-nome").fill("Condicao Sair Sem Salvar"),
    campo: (p) => p.getByTestId("condicao-nome"),
    valor: "Condicao Sair Sem Salvar",
  },
];

test("formulários de rota (ROB-56): sair com algo digitado pergunta; salvar não", async ({ page }, info) => {
  test.setTimeout(TEMPO.outro(900_000)); // sete formulários × três passos, no toque e com a máquina carregada
  const { celular } = perfil(info);
  await cadastrarEmpresa(page, "Empresa ROB56", emailUnico("rob56", info), { nome: "Admin Sair" });

  for (const c of casosRota) await passosDoCaso(page, c, celular);

  for (const [c, salvar, destino] of [
    [casosRota[5], "salvar", /\/cadastros\/funcionarios\/[0-9a-f-]{36}$/],
    [casosRota[6], "salvar-condicao", /\/configuracoes\/condicoes-pagamento$/],
  ] as const) {
    await test.step(`${c.nome}: salvar não pergunta`, async () => {
      await abrirNovo(page, c);
      await c.digitar(page);
      await page.getByTestId(salvar).click();
      await expect(page).toHaveURL(destino);
      await expect(aviso(page)).toHaveCount(0);
      await page.goBack();
      await expect(aviso(page)).toHaveCount(0);
    });
  }
});
