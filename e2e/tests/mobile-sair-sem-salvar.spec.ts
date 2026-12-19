// ROB-21: formulário longo com algo digitado e não salvo pergunta antes de sair («Sair sem salvar?»): troca de rota, voltar do navegador
// (o gesto de voltar do Android) e F5/fechar a aba. «Continuar editando» mantém tudo; «Sair sem salvar» sai; tela sem toque e salvar não perguntam.
import { expect, test, type Page } from "@playwright/test";
import { conferirAlturaDeToque, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { irPara } from "./helpers/navegacao";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

type Caso = {
  nome: string;
  lista: string;
  novo: string;
  abrir?: (p: Page) => Promise<void>; // depois de clicar em «Novo», até o formulário que se quer testar
  digitar: (p: Page) => Promise<void>;
  campo: (p: Page) => ReturnType<Page["locator"]>;
  valor: string;
};

const casos: Caso[] = [
  {
    nome: "cadastro completo",
    lista: "/cadastros/clientes",
    novo: "/cadastros/clientes/novo",
    abrir: async (p) => {
      await p.getByRole("button", { name: "Ver formulário completo" }).locator("visible=true").first().click();
      await expect(p.getByTestId("salvar")).toBeVisible();
    },
    digitar: (p) => p.getByTestId("nome").fill("Cliente Sair Sem Salvar"),
    campo: (p) => p.getByTestId("nome"),
    valor: "Cliente Sair Sem Salvar",
  },
  { nome: "produto", lista: "/itens/produtos", novo: "/itens/produtos/novo", digitar: (p) => p.getByTestId("nome").fill("Produto Sair Sem Salvar"), campo: (p) => p.getByTestId("nome"), valor: "Produto Sair Sem Salvar" },
  { nome: "lançamento", lista: "/financeiro/contas-a-pagar", novo: "/financeiro/contas-a-pagar/novo", digitar: (p) => p.getByTestId("lanc-descricao").fill("Conta Sair Sem Salvar"), campo: (p) => p.getByTestId("lanc-descricao"), valor: "Conta Sair Sem Salvar" },
  { nome: "compra", lista: "/estoque/compras-produtos", novo: "/estoque/compras-produtos/nova", digitar: (p) => p.getByLabel("Número da NF-e").fill("98765"), campo: (p) => p.getByLabel("Número da NF-e"), valor: "98765" },
  {
    nome: "orçamento",
    lista: "/orcamentos",
    novo: "/orcamentos/novo",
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
  await p.locator(`a[href="${c.novo}"]:visible`).first().click(); // navegação do app: a lista fica no histórico
  if (c.abrir) await c.abrir(p);
}

test("formulários longos: sair com algo digitado pergunta; salvar e tela sem toque não", async ({ page }, info) => {
  test.setTimeout(TEMPO.outro(540_000)); // cinco formulários × três passos; no toque e com a máquina carregada passa de 6 min
  const { celular, toque } = perfil(info);
  const email = emailUnico("rob21", info);
  await cadastrarEmpresa(page, "Empresa ROB21", email, { nome: "Admin Sair" });

  for (const c of casos) {
    await test.step(`${c.nome}: sem digitar não pergunta`, async () => {
      await abrirNovo(page, c);
      await page.locator("a.back:visible").first().click();
      await expect(page).toHaveURL(new RegExp(`${c.lista}$`));
      await expect(aviso(page)).toHaveCount(0);
    });

    await test.step(`${c.nome}: troca de rota`, async () => {
      await abrirNovo(page, c);
      await c.digitar(page);
      await page.locator("a.back:visible").first().click();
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
      await expect(c.campo(page)).toHaveValue(c.valor);
      await page.locator("a.back:visible").first().click();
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
      await expect(c.campo(page)).toHaveValue(c.valor);
      await page.goBack();
      await sair(page).click();
      await expect(page).toHaveURL(new RegExp(`${c.lista}$`));
    });
  }

  await test.step("menu (gaveta no toque, dock no computador) para outro módulo: pergunta, e o histórico não ganha entrada sobrando", async () => {
    const c = casos[1];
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
    await page.getByTestId("salvar").click();
    await expect(page).toHaveURL(/\/cadastros\/clientes\/[0-9a-f-]{36}$/);
    await expect(aviso(page)).toHaveCount(0);
    await page.goBack();
    await expect(aviso(page)).toHaveCount(0);
  });
});
