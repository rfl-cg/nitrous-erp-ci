import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { configFiscal, configNfse } from "./helpers/nfse";
import { TEMPO } from "./helpers/tempos";
import { notaNoCelular } from "./helpers/nota-celular";

// ROB-30: as listas que paravam na 200.ª linha. As respostas da API são interceptadas (semear 200+ notas ou vendas não cabe num E2E).
// - Notas de compra: `useListaPaginada`; no toque, «Carregar mais» pede a 2.ª página; no computador, uma chamada de 200 (como antes)
//   e, havendo mais, o aviso «Mostrando 200 de N» em vez de cortar calado.
// - Transações de pagamento: o mesmo, e a situação vai para a API (`situacao=`), não filtra só as linhas já carregadas.
// - Entregas › Nova carga: com `total` maior que as linhas recebidas, avisa «Mostrando 200 de 350; refine pelo prazo».
// ROB-34: o aviso do corte é o padrão do `CarregarMais`; a NFS-e (que cortava calada no computador) com 201 notas reais, criadas pela API.

async function abrirEmpresa(page: Page, nome: string, info: TestInfo) {
  const email = emailUnico("listas200", info);
  await cadastrarEmpresa(page, `${nome} E2E`, email, { nome: "Admin Listas" });
  return email;
}

const nota = (i: number) => ({
  id: `00000000-0000-4000-8000-${String(i).padStart(12, "0")}`,
  chave: `35${String(i).padStart(42, "0")}`,
  compra_id: "",
  compra_numero: null,
  criado_em: "2026-12-01T12:00:00Z",
  emissao: "2026-12-01T12:00:00Z",
  fornecedor_documento: "11222333000181",
  fornecedor_id: "",
  fornecedor_nome: `Fornecedor ${i}`,
  loja_id: "",
  loja_nome: "",
  manifestacao: "",
  manifestacao_enviada: false,
  manifestacao_justificativa: "",
  manifestacao_protocolo: "",
  manifestada_em: null,
  numero: String(1000 + i),
  serie: "1",
  situacao: "recebida",
  tipo: "nfe",
  valor_total: "10.00",
});

test("notas de compra: a 2.ª página vem pelo «Carregar mais» no toque", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await abrirEmpresa(page, "Notas Compras Paginas", info);

  const pedidas: { page: number; per: number }[] = [];
  await page.route(/\/v1\/fiscal\/notas-compras\?/, async (route) => {
    if (route.request().method() !== "GET") return route.fallback();
    const u = new URL(route.request().url());
    const pg = Number(u.searchParams.get("page") ?? 1);
    const per = Number(u.searchParams.get("per_page") ?? 200);
    pedidas.push({ page: pg, per });
    const total = per + 5; // sempre uma 2.ª página com 5
    const ini = (pg - 1) * per;
    const items = Array.from({ length: Math.max(0, Math.min(per, total - ini)) }, (_, k) => nota(ini + k + 1));
    await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ items, page: pg, per_page: per, total, soma: "0.00" }) });
  });

  await page.goto("/fiscal/notas-compras");
  const linhas = page.getByTestId("linha-nota-compra");
  await expect(linhas.first()).toBeVisible();
  const per = pedidas[0]!.per;
  await expect(linhas).toHaveCount(per);

  if (per === 200) {
    // computador: uma chamada só, sem botão (como as outras listas fiscais), mas com o aviso do corte
    await expect(page.getByTestId("carregar-mais")).toHaveCount(0);
    await expect(page.getByTestId("lista-truncada")).toHaveText("Exibindo 200 de 205.");
    return;
  }
  await expect(page.getByTestId("lista-truncada")).toHaveCount(0);
  const mais = page.getByTestId("carregar-mais");
  await expect(mais).toHaveText("Carregar mais 5");
  // no celular a lista busca a próxima página sozinha quando o fim se aproxima: basta rolar até ele
  if (notaNoCelular(page)) await mais.scrollIntoViewIfNeeded();
  else await mais.click();
  await expect(linhas).toHaveCount(per + 5);
  expect(pedidas.some((p) => p.page === 2)).toBeTruthy();
  await expect(page.getByTestId("carregar-mais")).toHaveCount(0);
  await expect(page.getByText(`Fornecedor ${per + 5}`, { exact: true })).toBeVisible();
  await semRolagemLateral(page);
});

const transacao = (i: number, emNotas = 0) => ({
  id: `00000000-0000-4000-b000-${String(i).padStart(12, "0")}`,
  loja_id: "",
  id_transacao: `TXID-LISTA-${String(i).padStart(4, "0")}`,
  meio: "17",
  meio_nome: "Pix QRCode",
  cnpj_receb: "11222333000181",
  cnpj_base_psp: "00416968",
  valor: "10.00",
  origem: "",
  observacao: "",
  em_notas: emNotas,
  criado_em: "2026-12-01T12:00:00Z",
});

test("transações de pagamento: paginadas e filtradas pela situação na API", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await abrirEmpresa(page, "Transacoes Paginas", info);

  const pedidas: URLSearchParams[] = [];
  await page.route(/\/v1\/fiscal\/transacoes-pagamento\?/, async (route) => {
    if (route.request().method() !== "GET") return route.fallback();
    const u = new URL(route.request().url());
    pedidas.push(u.searchParams);
    const pg = Number(u.searchParams.get("page") ?? 1);
    const per = Number(u.searchParams.get("per_page") ?? 200);
    if (u.searchParams.get("situacao") === "vinculada") {
      // a vinculada estaria além da 1.ª página: só a API filtrando a acha
      return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ items: [transacao(999, 1)], page: 1, per_page: per, total: 1 }) });
    }
    const total = per + 5;
    const ini = (pg - 1) * per;
    const items = Array.from({ length: Math.max(0, Math.min(per, total - ini)) }, (_, k) => transacao(ini + k + 1));
    await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ items, page: pg, per_page: per, total }) });
  });

  await page.goto("/fiscal/auxiliares?aba=transacoes");
  const linhas = page.getByTestId("linha-transacao");
  await expect(linhas.first()).toBeVisible();
  const per = Number(pedidas[0]!.get("per_page"));
  await expect(linhas).toHaveCount(per);
  if (per === 200) await expect(page.getByTestId("lista-truncada")).toHaveText("Exibindo 200 de 205.");
  else await expect(page.getByTestId("carregar-mais")).toHaveText("Carregar mais 5");

  await page.getByLabel("Situação da transação").selectOption("vinculada");
  await expect(linhas).toHaveCount(1);
  await expect(linhas.first()).toContainText("TXID-LISTA-0999");
  expect(pedidas.some((p) => p.get("situacao") === "vinculada")).toBeTruthy();
  await expect(page.getByTestId("lista-truncada")).toHaveCount(0);
  await expect(page.getByTestId("carregar-mais")).toHaveCount(0);
  await semRolagemLateral(page);
});

const venda = (i: number) => ({
  a_receber_sugerido: "0.00",
  atrasada: false,
  bairro: i % 2 ? "Barra" : "Pituba",
  cidade: "Salvador",
  cliente_id: `00000000-0000-4000-9000-${String(i).padStart(12, "0")}`,
  cliente_nome: `Cliente ${i}`,
  itens: 1,
  numero_venda: i,
  pagamento: "Dinheiro",
  pedido_id: `00000000-0000-4000-a000-${String(i).padStart(12, "0")}`,
  prazo_entrega: "",
  situacao: "faturada",
  total: "10.00",
});

test("nova carga: avisa quando há mais vendas do que as 200 listadas", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await abrirEmpresa(page, "Entregas Duzentas", info);

  let total = 350;
  await page.route(/\/v1\/entregas\/elegiveis\?/, async (route) => {
    if (route.request().method() !== "GET") return route.fallback();
    const items = Array.from({ length: 200 }, (_, k) => venda(k + 1));
    await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ items, page: 1, per_page: 200, total, prazos: { atrasadas: 0, futuras: 0, hoje: total, sem_prazo: 0 } }) });
  });

  await page.goto("/vendas/entregas");
  await page.getByTestId("entregas-nova-carga").click();
  await expect(page.getByTestId("entregas-selecionar-todas")).toHaveText("Selecionar as 200 listadas");
  const aviso = page.getByTestId("lista-truncada");
  await expect(aviso).toBeVisible();
  await expect(aviso).toHaveText("Exibindo 200 de 350; refine pelo prazo.");
  await semRolagemLateral(page);

  // sem excesso: sem aviso
  total = 200;
  await page.reload();
  await page.getByTestId("entregas-nova-carga").click();
  await expect(page.getByTestId("entregas-selecionar-todas")).toHaveText("Selecionar as 200 listadas");
  await expect(page.getByTestId("lista-truncada")).toHaveCount(0);
});

test("NFS-e no computador: com 201 notas, avisa «Mostrando 200 de 201» em vez de cortar calada", async ({ page, isMobile, hasTouch }, info) => {
  // no toque a lista pagina de 30 com «Carregar mais» (coberto pelo spec de NFS-e); o corte em 200 é só do computador (mouse, tela larga)
  test.skip(isMobile || hasTouch || (page.viewportSize()?.width ?? 0) < 768, "o corte em 200 é só do computador");
  test.setTimeout(TEMPO.varredura);
  const email = await abrirEmpresa(page, "NFSe Duzentas", info);
  const { post, put } = await apiLogada(page.request, email);
  await put("/fiscal/config", configFiscal("NFSe Duzentas Ltda", "NFSe Duzentas"));
  await put("/fiscal/nfse/config", configNfse());
  // 201 rascunhos (do mês corrente, que é o período com que a lista abre), de 10 em 10
  const N = 201;
  for (let i = 0; i < N; i += 10) {
    await Promise.all(Array.from({ length: Math.min(10, N - i) }, async (_, k) => {
      await post("/fiscal/nfse", { descricao: `Serviço ${i + k + 1}`, codigo_tributacao: "010101", valor_servicos: "10.00", aliquota_iss: "2.00", tomador: { documento: "11444777000161", nome: "Comercial Serra Ltda" } });
    }));
  }

  await page.goto("/fiscal/nfse");
  const linhas = page.getByTestId("linha-nfse");
  await expect(linhas).toHaveCount(200);
  await expect(page.getByTestId("carregar-mais")).toHaveCount(0);
  await expect(page.getByTestId("lista-truncada")).toHaveText("Exibindo 200 de 201.");
  await semRolagemLateral(page);
});
