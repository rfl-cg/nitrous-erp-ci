import { apiLogada, cadastrarEmpresa, emailsUnicos, SENHA, entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// LX-07b: quadro (kanban) das Entregas como segunda visão de Vendas › Entregas. Computador: arrastar o cartão (uma parada).
// Celular: abas e «Mover para…». Mesmas regras das ações da carga: a prova de entrega é obrigatória, o que não pode é recusado
// com o motivo e quem só vê não move nada. Roda também nos perfis de toque.

const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

test("quadro de entregas: separar, sair, prova obrigatória, não entregue, desfazer, recusas e quem só vê", async ({ page, browser }, info) => {
  test.setTimeout(TEMPO.varredura);
  const touch = perfil(info).toque;
  const minimo = touch ? 44 : 0;
  const emails = emailsUnicos("quadro.ent", info);
  const email = emails("admin");
  const leitor = emails("leitor");
  await cadastrarEmpresa(page, "Quadro Entregas E2E", email, { nome: "Admin Quadro" });
  const api = await apiLogada(page.request, email);

  // ---- preparo: 3 vendas faturadas (a primeira com valor a receber), 2 cargas e um usuário que só vê ----
  const lojaId = (await api.get("/lojas"))[0].id as string;
  const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const item = (await api.post("/produtos", { nome: "Arroz Quadro Entrega", custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] })).id as string;
  const formas = (await api.get("/formas-pagamento")) as { id: string }[];
  const hoje = hojeBR();
  const venda = async (nome: string, comParcela: boolean) => {
    const cli = (await api.post("/clientes", { tipo_pessoa: "PF", nome })).id as string;
    return api.post("/vendas", { cliente_id: cli, data: hoje, itens: [{ item_id: item, quantidade: "2" }], ...(comParcela ? { parcelas: [{ vencimento: hoje, valor: "20,00", forma_id: formas[0]!.id }] } : {}) });
  };
  const v1 = await venda("Cliente Um do Quadro", true);
  const v2 = await venda("Cliente Dois do Quadro", false);
  const v3 = await venda("Cliente Tres do Quadro", false);
  const func = (await api.post("/funcionarios", { nome: "Diego Entregador", lojas: [lojaId], acesso: { permitir: false } })).id as string;
  const conta = (await api.post("/financeiro/contas-bancarias", { nome: "Caixa Diego", saldo_inicial: "0" })).id as string;
  const entregue = (await api.post("/situacoes-pedido/venda", { nome: "Entregue", cor: "azul", lanca_estoque: true, lanca_financeiro: true })).id as string;
  await api.put("/entregas/config", { situacao_entregue_id: entregue, entregadores: [{ funcionario_id: func, conta_id: conta }] });
  const cargaA = await api.post("/entregas", { entregador_id: func, paradas: [{ pedido_id: v1.id, receber: true }, { pedido_id: v2.id, receber: false }] });
  const cargaB = await api.post("/entregas", { entregador_id: func, paradas: [{ pedido_id: v3.id, receber: false }] });
  for (const [c, v] of [[cargaA, v1], [cargaB, v3], [cargaA, v2]] as const) {
    const par = ((await api.get(`/entregas/${c.id}`)).paradas as { pedido_id: string; numero_venda: number }[]).find((x) => x.pedido_id === v.id)!;
    v.numero_venda = par.numero_venda;
  }
  const grupoVer = (await api.post("/grupos-acesso", { nome: "Só vê entregas", permissoes: ["vendas.entregas.ver"] })).id as string;
  await api.post("/funcionarios", { nome: "Leitor Entregas", email: leitor, lojas: [lojaId], acesso: { permitir: true, grupo_id: grupoVer, senha: SENHA } });
  const carga = (id: string) => api.get(`/entregas/${id}`);
  const parada = async (c: { id: string }, v: { id: string }) => (await carga(c.id)).paradas.find((p: { pedido_id: string }) => p.pedido_id === v.id);

  // ---- a lista segue como padrão; o alternador leva ao quadro ----
  await page.goto("/vendas/entregas");
  await expect(page.getByTestId("entrega-linha").first()).toBeVisible();
  await expect(page.getByTestId("visao-lista")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("quadro-entregas")).toHaveCount(0);
  await page.getByTestId("visao-quadro").click();
  await expect(page.getByTestId("quadro-entregas")).toBeVisible();
  const celular = (await page.evaluate(() => document.documentElement.dataset.ui)) === "celular";
  await expect(page.getByTestId("cartao-entrega").first()).toBeVisible();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  const cartao = (v: { numero_venda: number }) => page.getByTestId("cartao-entrega").filter({ hasText: new RegExp(`venda nº ${v.numero_venda}`) });
  const irParaAba = async (nome: string) => celular && (await page.getByRole("tab", { name: new RegExp(nome) }).click());
  const moverPelaTela = async (v: { numero_venda: number }, destino: string, de: string) => {
    if (celular) {
      await irParaAba(de);
      await cartao(v).getByTestId("mover-para").click();
      await page.getByRole("radio", { name: new RegExp(`^${destino}( |$)`) }).click();
    } else {
      await cartao(v).getByRole("button", { name: /Ações da venda/ }).click();
      await page.getByTestId(`mover-${destino}`).click();
    }
  };
  const arrastar = async (v: { numero_venda: number }, destino: string) => {
    const col = page.getByTestId(`coluna-${destino}`);
    await cartao(v).evaluate((el) => el.closest<HTMLElement>("[data-col]")!.scrollIntoView({ inline: "start", block: "nearest" }));
    await cartao(v).hover({ position: { x: 40, y: 30 } });
    await page.mouse.down();
    const a = (await cartao(v).boundingBox()) ?? { x: 100, y: 100, width: 100, height: 100 };
    await page.mouse.move(a.x + 52, a.y + 42, { steps: 3 });
    // coluna fora da janela: com o arrasto em curso, rola o quadro até ela (o cartão em voo é fixo na tela)
    await col.evaluate((el) => el.scrollIntoView({ inline: "center", block: "nearest" }));
    await page.mouse.move(a.x + 60, a.y + 50);
    const para = (await col.boundingBox())!;
    await page.mouse.move(para.x + para.width / 2, para.y + 160, { steps: 12 });
    await page.mouse.up();
  };
  const mover = (v: { numero_venda: number }, destino: string, de: string) => (celular ? moverPelaTela(v, destino, de) : arrastar(v, destino));

  // ---- as três paradas começam em «A separar» ----
  if (!celular) {
    await expect(page.getByTestId("coluna-A separar").getByTestId("cartao-entrega")).toHaveCount(3);
    await expect(page.getByTestId("coluna-Em rota").getByTestId("cartao-entrega")).toHaveCount(0);
  } else {
    await irParaAba("A separar");
    await expect(page.getByTestId("cartao-entrega")).toHaveCount(3);
  }
  await expect(cartao(v1)).toContainText("Cliente Um do Quadro");
  await expect(cartao(v1)).toContainText(`Carga nº ${cargaA.numero}`);
  await expect(cartao(v1)).toContainText("2 volumes");

  // ---- movimentos que não existem são recusados com o motivo (nada muda) ----
  await mover(v3, "Em rota", "A separar");
  await expect(page.getByText("Conclua a separação antes de a carga sair")).toBeVisible();
  await moverPelaTela(v3, "Entregue", "A separar");
  await expect(page.getByText("A carga ainda não está em rota")).toBeVisible();
  expect((await carga(cargaB.id)).status).toBe("separando");
  await expect(page.getByRole("dialog")).toHaveCount(0);

  // ---- separar: confirma e a carga inteira passa para «Na carga» ----
  await mover(v3, "Na carga", "A separar");
  await expect(page.getByRole("dialog", { name: /Marcar a carga nº \d+ como separada/ })).toBeVisible();
  await verificaLayout(page, { minimo });
  await page.getByRole("button", { name: "Cancelar" }).click();
  expect((await carga(cargaB.id)).status).toBe("separando");
  await moverPelaTela(v3, "Na carga", "A separar");
  await page.getByTestId("confirmar-mover").click();
  await expect.poll(async () => (await carga(cargaB.id)).status).toBe("pronta");
  await moverPelaTela(v1, "Na carga", "A separar"); // a carga A tem duas paradas: as duas vão juntas
  await page.getByTestId("confirmar-mover").click();
  await expect.poll(async () => (await carga(cargaA.id)).status).toBe("pronta");
  await irParaAba("Na carga");
  await expect(cartao(v2)).toBeVisible();

  // ---- sair para a rota ----
  await mover(v3, "Em rota", "Na carga");
  await expect(page.getByRole("dialog", { name: /A carga nº \d+ sai para a entrega/ })).toBeVisible();
  await page.getByTestId("confirmar-mover").click();
  await expect.poll(async () => (await carga(cargaB.id)).status).toBe("em_rota");
  await moverPelaTela(v1, "Em rota", "Na carga");
  await page.getByTestId("confirmar-mover").click();
  await expect.poll(async () => (await carga(cargaA.id)).status).toBe("em_rota");
  await irParaAba("Em rota");
  await expect(cartao(v1)).toBeVisible();

  // ---- entregar: a prova é obrigatória (nada de confirmar sem foto ou assinatura e sem quem recebeu) ----
  await mover(v3, "Entregue", "Em rota");
  const prova = page.getByRole("dialog", { name: /Entrega da venda nº/ });
  await expect(prova).toBeVisible();
  await verificaLayout(page, { minimo });
  const confirmarProva = page.getByTestId("prova-confirmar");
  await expect(confirmarProva).toBeDisabled();
  await page.getByTestId("prova-nome").fill("Juliana");
  await expect(confirmarProva).toBeDisabled(); // só o nome não basta
  await page.getByTestId("prova-foto").setInputFiles({ name: "porta.png", mimeType: "image/png", buffer: PNG });
  await expect(prova.getByRole("img", { name: "Foto da entrega" })).toBeVisible();
  await expect(confirmarProva).toBeEnabled();
  await confirmarProva.click();
  await expect.poll(async () => (await parada(cargaB, v3)).status).toBe("entregue");
  expect((await parada(cargaB, v3)).tem_foto).toBe(true);
  await irParaAba("Entregue");
  await expect(cartao(v3)).toBeVisible();

  // ---- parada com valor a receber: a forma de pagamento também é obrigatória ----
  await mover(v1, "Entregue", "Em rota");
  await page.getByTestId("prova-nome").fill("Marcos");
  await page.getByTestId("prova-foto").setInputFiles({ name: "porta.png", mimeType: "image/png", buffer: PNG });
  await expect(page.getByTestId("prova-confirmar")).toBeDisabled();
  await page.getByTestId("prova-forma-pix").click();
  await page.getByTestId("prova-confirmar").click();
  await expect.poll(async () => (await parada(cargaA, v1)).status).toBe("entregue");
  expect((await parada(cargaA, v1)).forma_recebimento).toBe("pix");

  // ---- não entregue: o motivo é obrigatório e a mercadoria volta ----
  await mover(v2, "Não entregue", "Em rota");
  await expect(page.getByRole("dialog", { name: /Não entregue: venda nº/ })).toBeVisible();
  await expect(page.getByTestId("falhou-registrar")).toBeDisabled();
  await page.getByRole("button", { name: "Cliente ausente" }).click();
  await page.getByTestId("falhou-registrar").click();
  await expect.poll(async () => (await parada(cargaA, v2)).status).toBe("nao_entregue");
  await irParaAba("Não entregue");
  await expect(cartao(v2)).toBeVisible();

  // ---- entregue ↔ não entregue não é direto: desfaz primeiro ----
  await moverPelaTela(v2, "Entregue", "Não entregue");
  await expect(page.getByText("desfaça a falha antes")).toBeVisible();
  expect((await parada(cargaA, v2)).status).toBe("nao_entregue");

  // ---- desfazer: de volta para «Em rota» (pede confirmação; estorna o recebimento) ----
  await moverPelaTela(v1, "Em rota", "Entregue");
  await expect(page.getByRole("dialog", { name: "Desfazer esta entrega?" })).toBeVisible();
  await page.getByTestId("confirmar-mover").click();
  await expect.poll(async () => (await parada(cargaA, v1)).status).toBe("pendente");
  await irParaAba("Em rota");
  await expect(cartao(v1)).toBeVisible();

  // ---- a visão fica lembrada na conta ----
  await expect.poll(async () => (await api.get("/eu/preferencias")).visao_entregas?.visao).toBe("quadro");
  await page.evaluate(() => Object.keys(localStorage).filter((k) => k.startsWith("nitrous.preferencias-ui.")).forEach((k) => localStorage.removeItem(k)));
  await page.reload();
  await expect(page.getByTestId("quadro-entregas")).toBeVisible();
  await expect(page.getByTestId("visao-quadro")).toHaveAttribute("aria-pressed", "true");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  // ---- quem só vê: colunas travadas, cartão fixo, nada de «Mover para…» ----
  const ctx = await contextoDoPerfil(browser, info);
  try {
    const p2 = await ctx.newPage();
    await entrar(p2, leitor, { aguardarSaida: true });
    await p2.goto("/vendas/entregas");
    await p2.getByTestId("visao-quadro").click();
    await expect(p2.getByTestId("quadro-entregas")).toBeVisible();
    const abaEntregue = p2.getByRole("tab", { name: /Entregue/ });
    if (await abaEntregue.count()) await abaEntregue.first().click();
    await expect(p2.getByTestId("cartao-entrega").first()).toBeVisible();
    await expect(p2.getByTestId("cartao-entrega").first()).toHaveAttribute("title", /não tem permissão/);
    await expect(p2.getByTestId("mover-para")).toHaveCount(0);
    if (!celular) {
      await expect(p2.getByTestId("coluna-travada")).toHaveCount(5);
      await p2.getByRole("button", { name: /Ações da venda/ }).first().click();
      await expect(p2.getByRole("button", { name: "Ver a carga" })).toBeVisible();
      await expect(p2.getByTestId("mover-A separar")).toHaveCount(0);
    } else {
      await expect(p2.getByText("Seu perfil não pode mover cartões para esta coluna.")).toBeVisible();
    }
  } finally {
    await ctx.close();
  }
});
