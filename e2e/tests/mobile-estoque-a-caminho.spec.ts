import { expect, test } from "@playwright/test";
import { semRolagemLateral, aplicarTema } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// EST-09 — «A caminho» na grade de saldo do produto (Estoque da ficha) e aviso «transferência chegando» no sino da loja de destino.
// Sem transferência em trânsito a coluna não existe; com ela, a quantidade e o número aparecem sem depender de passar o mouse e a
// página não estoura na horizontal, nos dois temas. Roda em todos os perfis (computador e toque): nada amarrado ao nome do perfil.

test("EST-09 a caminho na grade de saldo e aviso no sino", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("est09", test.info());
    await cadastrarEmpresa(page, "A Caminho EST09", email, { nome: "Admin EST09" });
    const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const me = await (await page.request.get("/v1/auth/me", { headers })).json();
    const origem = me.loja_atual.id as string;
    const l2 = await page.request.post("/v1/lojas", { headers, data: { nome: "Filial EST09" } });
    expect(l2.ok(), await l2.text()).toBeTruthy();
    const destino = (await l2.json()).id as string;
    const prod = await page.request.post("/v1/produtos", { headers, data: { nome: "Sabão EST09", custo: "10,00", lojas: [{ loja_id: origem, minimo: "1", atual: "20" }, { loja_id: destino, minimo: "0", atual: "0" }] } });
    expect(prod.ok(), await prod.text()).toBeTruthy();
    const item = (await prod.json()).id as string;
    const transferir = async (q: string) => {
      const r = await page.request.post("/v1/transferencias", { headers, data: { loja_origem_id: origem, loja_destino_id: destino, itens: [{ item_id: item, quantidade: q }] } });
      expect(r.ok(), await r.text()).toBeTruthy();
      return (await r.json()) as { id: string };
    };
    // o sino: o aviso «transferência chegando» da loja de destino (a pessoa que criou, com acesso às duas lojas, também o recebe)
    const aviso = async () => {
      const r = await page.request.get("/v1/notificacoes?per_page=200", { headers });
      expect(r.ok(), await r.text()).toBeTruthy();
      const itens = ((await r.json()).items ?? []) as { aviso: string; lida: boolean; loja_id?: string }[];
      return itens.filter((n) => n.aviso === "transferencia_chegando");
    };
    const ehCelular = async () => (await page.evaluate(() => document.documentElement.dataset.ui)) === "celular";
    const abrirEstoque = async () => {
      await page.goto(`/itens/produtos/${item}`);
      if (await ehCelular()) {
        await expect(page.getByText("Estoque por loja")).toBeVisible();
      } else {
        await page.getByRole("tab", { name: "Estoque" }).click();
        await expect(page.getByText("Estoque total")).toBeVisible();
      }
    };
    const semEstouro = async () => {
      for (const tema of ["light", "dark"]) {
        await aplicarTema(page, tema);
        await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `Estouro horizontal (${tema})` });
      }
    };

    // modo desligado (padrão): transferência instantânea, sem coluna
    await transferir("1");
    expect(await aviso()).toHaveLength(0); // modo desligado não avisa
    await abrirEstoque();
    await expect(page.getByTestId("col-a-caminho")).toHaveCount(0);
    await expect(page.getByTestId("a-caminho-valor")).toHaveCount(0);

    // modo de trânsito ligado: a coluna aparece com a quantidade e o número
    const cfg = await (await page.request.get("/v1/estoque/configuracoes", { headers })).json();
    cfg.transferencia_transito = true;
    expect((await page.request.put("/v1/estoque/configuracoes", { headers, data: cfg })).ok()).toBeTruthy();
    const tr = await transferir("5");
    const chegando = await aviso();
    expect(chegando).toHaveLength(1);
    expect(chegando[0].lida).toBe(false);
    expect(chegando[0].loja_id).toBe(destino);
    await abrirEstoque();
    // no modo celular a ficha mostra «a receber» direto na linha da loja (sem tabela nem cabeçalho de coluna)
    if (!(await ehCelular())) await expect(page.getByTestId("col-a-caminho")).toBeVisible();
    await expect(page.getByTestId("a-caminho-valor")).toBeVisible();
    await expect(page.getByTestId("a-caminho-valor")).toContainText("5");
    await expect(page.getByTestId("a-caminho-valor")).toContainText("nº");
    await semEstouro();

    // recebida: a coluna some
    expect((await page.request.post(`/v1/transferencias/${tr.id}/receber`, { headers, data: {} })).ok()).toBeTruthy();
    expect((await aviso()).every((n) => n.lida)).toBe(true); // resolvido no recebimento
    await abrirEstoque();
    await expect(page.getByTestId("col-a-caminho")).toHaveCount(0);
    await expect(page.getByTestId("a-caminho-valor")).toHaveCount(0);
  } finally {
    await page.close();
  }
});
