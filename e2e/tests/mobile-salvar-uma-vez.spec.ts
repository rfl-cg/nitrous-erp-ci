// TEST-85 (ROB-84/85): o duplo clique em «Salvar» manda UM pedido só. O servidor fica lento (o `POST` fica preso numa rota do Playwright até o teste
// soltar), o botão leva dois cliques no mesmo instante, e o spec confere: um único `POST` saiu, o botão ficou `disabled` e `aria-busy` enquanto grava,
// o modal fecha e a lista ganha UM registro novo. Sem este spec, trocar `useAcaoUnica` por um estado volta o defeito sem ninguém ver (o estado só vale
// depois do re-render; a guarda do hook é um `ref`). Três telas (contas bancárias, canais de venda, situações de compra). Canais e Situações clicam duas
// vezes no mesmo turno do navegador (`el.click()` duas vezes seguidas: só a guarda em `ref` segura o segundo); Contas usa `clickCount: 2`, o gesto real do
// mouse, como teste de fumaça (o `disabled` sozinho também o seguraria).
// Computador e todos os perfis de toque: nada aqui depende do nome do perfil.
import { expect, test, type Locator, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { SENHA } from "./helpers/empresa";
import { contarRequisicoes, segurarRequisicao, semNovaRequisicao } from "./helpers/requisicoes";
import { TEMPO } from "./helpers/tempos";

type Gesto = "clickCount" | "mesmo-instante";

type Tela = {
  nome: string;
  rota: string;
  /** a aba que abre a tela (a aba inicial da página fica de fora) */
  aba?: string;
  /** o pathname do `POST` que grava */
  post: string;
  novo: (p: Page) => Locator;
  /** o campo de nome do formulário que abre */
  campoNome: (p: Page) => Locator;
  salvar: (p: Page) => Locator;
  /** o botão que edita o registro recém-criado: existe uma vez só, por nome, na tabela e nos cartões do celular */
  editar: (p: Page, nome: string) => Locator;
  /** o aviso de «gravou» (toast) */
  aviso: string;
  gesto: Gesto;
};

const TELAS: Tela[] = [
  {
    nome: "Financeiro › Auxiliares › Contas bancárias",
    rota: "/financeiro/auxiliares",
    post: "/v1/financeiro/contas-bancarias",
    novo: (p) => p.getByTestId("nova-conta"),
    campoNome: (p) => p.getByTestId("conta-nome"),
    salvar: (p) => p.getByTestId("salvar-conta"),
    editar: (p, nome) => p.getByRole("button", { name: `Editar ${nome}`, exact: true }),
    aviso: "Conta salva",
    gesto: "clickCount",
  },
  {
    nome: "Vendas › Auxiliares › Canais",
    rota: "/vendas/auxiliares",
    aba: "Canais",
    post: "/v1/canais-venda",
    novo: (p) => p.getByRole("button", { name: "Novo canal de venda", exact: true }),
    campoNome: (p) => p.getByLabel("Nome do canal"),
    salvar: (p) => p.getByRole("dialog").getByRole("button", { name: "Salvar", exact: true }),
    editar: (p, nome) => p.getByRole("button", { name: `Editar ${nome}`, exact: true }),
    aviso: "Salvo",
    gesto: "mesmo-instante",
  },
  {
    nome: "Estoque › Auxiliares › Situações de compras",
    rota: "/estoque/auxiliares",
    post: "/v1/situacoes-compra",
    novo: (p) => p.getByTestId("nova-situacao"),
    campoNome: (p) => p.getByLabel("Nome da situação"),
    salvar: (p) => p.getByTestId("salvar-situacao"),
    editar: (p, nome) => p.getByRole("button", { name: `Editar ${nome}`, exact: true }),
    aviso: "Situação salva",
    gesto: "mesmo-instante",
  },
];

/**
 * Os dois cliques de cada caso. `mesmo-instante` é o que prova a guarda: `click()` duas vezes no mesmo turno do navegador, sem espera entre eles, é a
 * janela em que só o `ref` do `useAcaoUnica` segura o segundo (um estado com `disabled` sozinho valeria só depois do re-render). `clickCount: 2` é o gesto
 * de entrada real (mouse), um teste de fumaça: o botão desabilitado também o seguraria.
 */
async function clicarDuasVezes(botao: Locator, gesto: Gesto) {
  if (gesto === "clickCount") {
    await botao.click({ clickCount: 2 });
  } else {
    await botao.evaluate((el) => {
      (el as HTMLElement).click();
      (el as HTMLElement).click();
    });
  }
}

test("«Salvar» clicado duas vezes seguidas manda um pedido só (contas, canais e situações de compra)", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, post } = await empresaPorApi(page.request, { prefixo: "salvar.uma.vez", empresa: "Loja Salvar Uma Vez", nome: "Admin Salvar" }, info);
  await post("/primeiro-acesso/encerrar", { acao: "dispensar" });
  const sessao = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(sessao.ok(), await sessao.text()).toBeTruthy();

  for (const t of TELAS) {
    await test.step(t.nome, async () => {
      const nome = `Uma vez ${t.nome.split(" › ").pop()}`.slice(0, 40);
      const pedidos = contarRequisicoes(page, "POST", t.post);
      const preso = await segurarRequisicao(page, t.post);
      try {
        await page.goto(t.rota);
        if (t.aba) await page.getByRole("tab", { name: t.aba, exact: true }).click();
        await t.novo(page).click();
        await t.campoNome(page).fill(nome);

        const salvar = t.salvar(page);
        await clicarDuasVezes(salvar, t.gesto);

        // o pedido está preso na rota: a janela da corrida está aberta. Enquanto grava, o botão fica travado e nenhum segundo pedido sai.
        await expect.poll(preso.chegaram, { message: "o primeiro POST chegou à rota" }).toBe(1);
        await expect(salvar).toBeDisabled();
        await expect(salvar).toHaveAttribute("aria-busy", "true");
        await semNovaRequisicao(page, "POST", [t.post]);
        expect(preso.chegaram(), "pedidos que chegaram à rota enquanto o primeiro grava").toBe(1);
        await expect(t.campoNome(page)).toBeVisible(); // ainda gravando: o modal segue aberto

        preso.liberar();
        await expect(page.getByText(t.aviso, { exact: true }).first()).toBeVisible();
        await expect(t.campoNome(page)).toHaveCount(0); // o modal fechou
        await expect(t.editar(page, nome)).toHaveCount(1); // um registro novo, não dois
        await semNovaRequisicao(page, "POST", [t.post]);
        expect(pedidos, "POST na API (contagem do navegador)").toHaveLength(1);
        expect(preso.chegaram()).toBe(1);
      } finally {
        preso.liberar(); // se o teste falhou antes de soltar, o pedido preso não trava o fechamento da página
      }
    });
  }
});
