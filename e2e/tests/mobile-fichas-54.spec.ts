import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { apiLogada, entrar, SENHA } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { emailUnico } from "./helpers/unico";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { abrirEnvio, abrirSecao, itemDoMenu } from "./helpers/pedido-celular";
import { abrirSecaoFin } from "./helpers/financeiro-celular";
import { ehCelular } from "./helpers/navegacao";

// fichas-54: as abas «Transações»/«Operações» das fichas, «Notas de compras» no menu de Compras, o cupom de presente, a menção com @
// e a foto, o anexo, o bairro e as colunas do funcionário. Roda nos perfis de toque e no computador.

test("fichas: transações, cupom de presente, menção e funcionário", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const api = await empresaPorApi(page.request, { prefixo: "fichas54", empresa: `Fichas ${Date.now()}`, nome: "Dona das Fichas" }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const cfg = await api.get("/vendas-config");
  await api.put("/vendas-config", { ...cfg, cupom_presente: true, vender_sem_pagamento: true });
  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente das Fichas" });
  const transportadora = await api.post("/transportadoras", { tipo_pessoa: "PF", nome: "Carreto das Fichas" });
  const fornecedor = await api.post("/fornecedores", { tipo_pessoa: "PF", nome: "Fornecedor das Fichas" });
  const servico = await api.post("/servicos", { nome: "Instalação", custo: "10", valor_venda: "50,00", lojas: [{ loja_id: loja }] });
  const itens = [{ item_id: servico.id, quantidade: "1" }];
  await api.post("/orcamentos", { cliente_id: cliente.id, data: "2026-11-08", itens });
  const venda = await api.post("/vendas", { cliente_id: cliente.id, data: "2026-11-08", transportadora_id: transportadora.id, itens });
  const grupo = await api.post("/grupos-acesso", { nome: "Balcão", permissoes: ["vendas.vendas.ver", "financeiro.receber.ver"] });
  const conta = await api.post("/financeiro/contas-a-receber", {
    descricao: "Serviço das fichas", competencia: "2026-11-01", vencimento: "2026-12-10", valor: "80,00", plano_conta_id: await planoDeContas(api, "receita"),
    forma_pagamento_id: await formaDePagamento(api, "boleto"), conta_bancaria_id: await contaBancaria(api),
  });
  const colega = emailUnico("fichas54colega", info);
  await api.post("/funcionarios", { nome: "Bia Balcão", email: colega, lojas: [loja], endereco: { bairro: "Ponto Novo" }, acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });

  await entrar(page, api.email, { titulo: "Dona" });
  const aba = page.getByTestId("transacoes");
  // CEL-04: no celular as transações são uma linha da ficha, em tela própria
  const abrirTransacoes = async () => {
    if (await ehCelular(page)) await page.getByTestId("registro-transacoes").click();
  };

  // cliente: vendas e orçamentos de verdade, com o seletor de tipo e a busca
  await page.goto(`/cadastros/clientes/${cliente.id}`);
  await abrirTransacoes();
  await expect(aba).toContainText("Venda nº 1");
  await page.getByTestId("transacoes-tipo").selectOption({ label: "Orçamentos" });
  await expect(aba).toContainText("Orçamento nº 1");
  await page.getByTestId("transacoes-busca").fill("999999");
  await expect(aba).toContainText("com esses filtros");

  // transportadora e fornecedor
  await page.goto(`/cadastros/transportadoras/${transportadora.id}`);
  await abrirTransacoes();
  await expect(aba).toContainText("Venda nº 1");
  await page.goto(`/cadastros/fornecedores/${fornecedor.id}`);
  await abrirTransacoes();
  await expect(aba).toContainText("Nenhuma compra");

  // Compras › Mais › Notas de compras abre a tela
  await page.goto("/estoque/compras-produtos");
  const { celular } = perfil(info); // CEL-10: no celular o menu é a folha «Mais ações»
  await page.getByRole("button", { name: celular ? "Mais ações" : "Mais", exact: true }).click();
  await page.getByRole(celular ? "button" : "link", { name: "Notas de compras" }).click();
  await expect(page).toHaveURL(/\/fiscal\/notas-compras/);

  // cupom de presente na tela da venda (ligado nas configurações) e menção com @
  await page.goto(`/vendas/${venda.id}`);
  await abrirEnvio(page, info);
  await expect(itemDoMenu(page, info, "cupom-presente", "Cupom de presente")).toBeVisible();
  await page.keyboard.press("Escape");
  await abrirSecao(page, info, "Anotações");
  await page.getByLabel("Adicionar comentário").fill("Separar a entrega,");
  await page.getByTestId("mencionar").selectOption("Bia Balcão");
  await expect(page.getByLabel("Adicionar comentário")).toHaveValue("Separar a entrega, @Bia Balcão ");
  await expect(page.getByText("Serão notificados: Bia Balcão")).toBeVisible();
  await page.getByRole("button", { name: "Comentar" }).click();
  await expect(page.getByLabel("Adicionar comentário")).toHaveValue("");
  // contexto próprio: entrar pela API em page.request trocaria a sessão da tela pela da Bia
  const bia = await apiLogada(request, colega);
  await expect.poll(async () => (await bia.get("/notificacoes")).items.map((n: { link: string }) => n.link)).toContain(`/vendas/${venda.id}`);

  // a mesma menção numa conta a receber
  await page.goto(`/financeiro/contas-a-receber/${conta.id}`);
  await abrirSecaoFin(page, info, "Anotações");
  await page.getByLabel("Novo comentário").fill("Cobrar na entrega,");
  await page.getByTestId("mencionar").selectOption("Bia Balcão");
  await expect(page.getByText("Serão notificados: Bia Balcão")).toBeVisible();
  await page.getByRole("button", { name: "Comentar" }).click();
  await expect(page.getByLabel("Novo comentário")).toHaveValue("");
  await expect.poll(async () => (await bia.get("/notificacoes")).items.map((n: { link: string }) => n.link)).toContain(`/financeiro/contas-a-receber/${conta.id}`);

  // cupom de presente no menu da linha da lista de vendas; a lista abre no mês corrente, por isso o relógio da tela fica no mês da venda
  await page.clock.setFixedTime(new Date("2026-11-20T15:00:00Z"));
  await page.goto("/vendas");
  // no celular a linha não tem menu: o cupom de presente fica no «Enviar» da venda, conferido acima
  if (!perfil(info).celular) {
    await page.getByRole("button", { name: "Ações do nº 1" }).click();
    await expect(page.getByTestId("cupom-presente")).toBeVisible();
    await page.keyboard.press("Escape");
  }

  // funcionário: foto e anexo no cadastro novo; lista com Grupo, filtro de bairro e colunas
  await page.goto("/cadastros/funcionarios/novo?completo=1");
  await page.getByTestId("func-nome").fill("Caio Com Foto");
  await page.getByTestId("escolher-foto").setInputFiles({ name: "foto.png", mimeType: "image/png", buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64") });
  // 6 MB: passa do limite comum, cabe no do funcionário
  await page.getByTestId("escolher-arquivos").setInputFiles({ name: "admissao.pdf", mimeType: "application/pdf", buffer: Buffer.concat([Buffer.from("%PDF-1.4\n"), Buffer.alloc(6 << 20)]) });
  await page.getByTestId("salvar").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Caio Com Foto");
  // a foto sobe depois do cadastro e a lista não a traz: confere na ficha
  // a busca tolera erro de digitação e também olha o e-mail (sorteado): escolhe pelo nome, não pela posição
  const caio = (await api.get("/funcionarios?q=Caio")).items.find((f: { nome: string }) => f.nome === "Caio Com Foto").id as string;
  await expect.poll(async () => (await api.get(`/funcionarios/${caio}`)).foto_id ?? "").not.toBe("");
  await page.goto("/cadastros/funcionarios");
  // no celular a tabela vira cartões: a lista é achada pelo nome, que vale nas duas formas
  const lista = page.locator('[aria-label="Funcionários"]');
  await expect(lista).toContainText("Balcão");
  await page.getByLabel("Filtrar por bairro").fill("ponto novo");
  await expect(lista.locator("tbody tr, article")).toHaveCount(1);
  await expect(lista).toContainText("Bia Balcão");
  // como nas outras listas, o menu de colunas some nas telas estreitas (styles.css, até 760 px)
  if ((page.viewportSize()?.width ?? 0) > 760) await expect(page.getByRole("button", { name: "Colunas" })).toBeVisible();

  // quem só vê a ficha não edita nada, mas baixa o anexo
  const olhar = await api.post("/grupos-acesso", { nome: "Só vê a equipe", permissoes: ["cadastros.funcionarios.ver"] });
  const leitor = emailUnico("fichas54leitor", info);
  await api.post("/funcionarios", { nome: "Lia Leitora", email: leitor, lojas: [loja], acesso: { permitir: true, grupo_id: olhar.id, senha: SENHA } });
  await entrar(page, leitor, { aguardarSaida: true });
  await page.goto(`/cadastros/funcionarios/${caio}`);
  await expect(page.getByTestId("func-nome")).toBeDisabled();
  const anexos = page.getByRole("table", { name: "Anexos" });
  await expect(anexos).toContainText("admissao.pdf");
  // no toque o PDF abre a folha «Imprimir e compartilhar»: o arquivo sai por «Baixar arquivo»
  const toque = (await page.locator("html").getAttribute("data-ui")) !== "desktop";
  const [baixa] = await Promise.all([
    page.waitForEvent("download"),
    (async () => {
      await anexos.getByRole("button", { name: "Baixar" }).click();
      if (toque) await page.locator(".documento-acoes").getByRole("button", { name: "Baixar arquivo" }).click();
    })(),
  ]);
  expect(baixa.suggestedFilename()).toBe("admissao.pdf");
});
