// TD-ERRO-LISTAS-c: telas do fiscal e da raiz de `pages` com a API em 500 mostram «Não foi possível carregar» e «Tentar de novo»,
// nunca o vazio («Nenhum registro de NFS-e…», «Nenhum webhook ainda», histórico vazio do pacote) nem um sumiço calado (contingências
// da NFC-e); tentar de novo recarrega e, sem dado, cai no estado de verdade. Na entrada, a falha das opções de cadastro aparece na
// mesma tela, sem mudar o formulário. Computador e os perfis de toque (a regra vem de `perfil(info)`, nunca do nome do perfil).
// UX-27: a NF-e que não carrega mostra o erro, não «Nota não encontrada»; os envios e o histórico dela que falham mostram o erro, não a lista vazia.
import { expect, test, type Page } from "@playwright/test";
import { destinatarioFiscal } from "./helpers/destinatario";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { configFiscal } from "./helpers/nfse";
import { conferirErroDeLista, conferirErroSemRede, type CasoDeErro } from "./helpers/erro-lista";
import { falharLista } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { abaDaNota } from "./helpers/nota-celular";

const abrirHistoricoPacote = async (p: Page, toque: boolean) => {
  // computador: botão no cabeçalho; toque: dentro de «Mais ações»
  if (toque) {
    await p.getByRole("button", { name: /Mais ações/ }).click();
    await p.getByTestId("abrir-pacote-contador-menu").click();
  } else await p.getByTestId("abrir-pacote-contador").click();
  await p.getByRole("dialog", { name: "Pacote do contador" }).getByRole("tab", { name: "Histórico" }).click();
};

const CASOS: CasoDeErro[] = [
  {
    nome: "contingências da NFC-e",
    url: "/fiscal/nfce",
    api: /\/v1\/fiscal\/nfce\/contingencias(\?|$)/,
    erro: "Não foi possível carregar as NFC-e em contingência",
    faixa: true,
    ausente: false, // o quadro some sem pendência, mas a lista da NFC-e já está na tela
    // sem pendência o quadro não aparece (como antes): o que sobra é a lista da NFC-e
    depois: (p) => p.getByRole("heading", { level: 1 }),
  },
  { nome: "NFS-e", url: "/fiscal/nfse", api: /\/v1\/fiscal\/nfse(\?|$)/, erro: "Não foi possível carregar as NFS-e", depois: (p) => p.getByRole("heading", { name: /^Nenhum registro de NFS-e/ }) },
  {
    nome: "histórico do pacote do contador",
    url: "/fiscal/nfe",
    api: /\/v1\/fiscal\/pacote-contador(\?|$)/,
    erro: "Não foi possível carregar os pacotes gerados",
    depois: (p) => p.getByTestId("pacote-hist-vazio"),
    ausente: false,
    abrir: abrirHistoricoPacote,
  },
  { nome: "webhooks", url: "/configuracoes/webhooks", api: /\/v1\/webhooks(\?|$)/, erro: "Não foi possível carregar os webhooks", depois: (p) => p.getByText("Nenhum webhook ainda") },
  { nome: "fechamento", url: "/configuracoes/fechamento", api: /\/v1\/config\/fechamento(\?|$)/, erro: "Não foi possível carregar o fechamento", depois: (p) => p.getByRole("region", { name: "Vendas", exact: true }) },
  { nome: "cobrança", url: "/configuracoes/cobranca", api: /\/v1\/financeiro\/cobranca\/config(\?|$)/, erro: "Não foi possível carregar a cobrança", depois: (p) => p.getByTestId("cobranca-loja").first() },
];

test("fiscal e configurações: tela que falha mostra o erro com «Tentar de novo», não o vazio", async ({ page }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque } = perfil(info);

  await test.step("entrada: opções de cadastro em 500", async () => {
    const f = await falharLista(page, /\/v1\/auth\/opcoes(\?|$)/, 1);
    await page.goto("/login");
    const erro = page.getByRole("alert").filter({ hasText: "Não foi possível carregar as opções de cadastro" });
    await expect(erro).toBeVisible();
    // o formulário de entrada continua igual, na mesma tela
    await expect(page).toHaveURL(/\/login(\?|$)/);
    await expect(page.getByLabel("E-mail")).toBeVisible();
    await expect(page.getByRole("button", { name: "Entrar", exact: true })).toBeEnabled();
    await expect(page.getByRole("link", { name: "Cadastre sua empresa" })).toHaveCount(0);
    const tentar = erro.getByRole("button", { name: "Tentar novamente" });
    if (toque) conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
    await tentar.click();
    await expect(page.getByRole("link", { name: "Cadastre sua empresa" })).toBeVisible();
    await expect(erro).toHaveCount(0);
    await expect(page).toHaveURL(/\/login(\?|$)/);
    expect(f.falhas()).toBe(1);
    await f.parar();
  });

  const email = `tderroc.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Erro Fiscal Raiz", email);

  // UX-27: um rascunho de NF-e pela API (o destinatário completo evita a rejeição por IBGE)
  const api = await apiLogada(page.request, email, { verificarGet: true });
  await api.put("/fiscal/config", configFiscal("Erro Fiscal Ltda", "Erro Fiscal"));
  const loja = ((await api.get("/lojas")) as { id: string }[])[0].id;
  const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const unidade = ((await api.get("/unidades")) as { id: string; sigla: string }[]).find((u) => u.sigla === "UN")!.id;
  const item = (await api.post("/produtos", { nome: "Arroz Erro Fiscal", ncm: "10063021", origem: 0, unidade_id: unidade, custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: loja, atual: "50" }] })).id as string;
  const natureza = ((await api.get("/fiscal/naturezas?per_page=100")).items as { id: string; nome: string }[]).find((n) => n.nome === "Venda de mercadoria")!.id;
  const nota = (await api.post("/fiscal/nfe", {
    natureza_id: natureza,
    destinatario: destinatarioFiscal("Destino Erro Fiscal"),
    itens: [{ item_id: item, quantidade: "1", valor_unit: "20,00" }],
  })) as { id: string; numero: number };
  const casosDaNota: CasoDeErro[] = [
    {
      nome: "detalhe da NF-e",
      url: `/fiscal/nfe/${nota.id}`,
      api: /\/v1\/fiscal\/nfe\/[0-9a-f-]{36}(\?|$)/,
      erro: "Não foi possível carregar a NF-e",
      // nunca «Nota não encontrada», como se tivesse sido excluída (UX-27)
      depois: (p) => p.getByRole("heading", { level: 1, name: new RegExp(`NF-e nº ${nota.numero}`) }),
    },
    {
      nome: "envios da NF-e",
      url: `/fiscal/nfe/${nota.id}`,
      api: /\/v1\/fiscal\/nfe\/[0-9a-f-]{36}\/envios(\?|$)/,
      erro: "Não foi possível carregar os envios",
      // a lista vazia diria que nenhum e-mail saiu (UX-27)
      depois: (p) => p.getByText("Ainda não há envios"),
      ausente: false,
      abrir: (p) => abaDaNota(p, "Envios"),
    },
    {
      nome: "histórico da NF-e",
      url: `/fiscal/nfe/${nota.id}`,
      api: /\/v1\/fiscal\/nfe\/[0-9a-f-]{36}\/eventos(\?|$)/,
      erro: "Não foi possível carregar o histórico",
      // a lista vazia diria que nada aconteceu com a nota (UX-27)
      depois: (p) => p.getByText("A NF-e foi criada e registrada no sistema"),
      ausente: false,
      abrir: (p) => abaDaNota(p, "Histórico"),
    },
  ];

  for (const c of [...CASOS, ...casosDaNota]) await test.step(`${c.nome}: 500`, () => conferirErroDeLista(page, c, { toque }));

  await test.step("webhooks: sem rede", () => conferirErroSemRede(page, CASOS.find((x) => x.nome === "webhooks")!));
});
