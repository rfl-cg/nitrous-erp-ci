import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { medirLayout, type OpcoesLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { continuar, escolherCliente } from "./helpers/pedido-passos";
import { escolherOpcaoToque } from "./helpers/campos";
import { definirQtdEstoque, salvarAjuste } from "./helpers/estoque-celular";
import { hoje, somarDias } from "./datas";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { abrirParteDoItem } from "./helpers/cadastro";
import { perderPrimeiraResposta } from "./helpers/falhar-rota";

// OE-26: lote e validade. Roda no computador e nos perfis de toque (sem amarrar nada ao nome do perfil: o que muda vem de `isMobile`
// e da largura da janela). Cobre a ficha do produto, a entrada com lote, «A vencer» com «Dar baixa» e a escolha de lote na venda.

const NOME_BUSCA = "Buscar produto por nome, código ou leitor";

test("lote e validade: ficha, entrada com lote, A vencer, dar baixa e escolha de lote na venda", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "lotes", empresa: "Lotes E2E", nome: "Dono Lotes", base }, info);
  // alvos de 44 px só valem no toque; no computador confere só que a página não rola para o lado
  const toque = perfil(info).toque;
  const celular = perfil(info).celular;
  const layout = async (o: OpcoesLayout = {}) => {
    const problemas = await medirLayout(page, o);
    expect(toque ? problemas : problemas.filter((x) => x.startsWith("rolagem"))).toEqual([]);
  };
  const lojas = await get("/lojas");
  const loja = lojas[0].id as string;
  const unidades = await get("/unidades");
  const produto = (nome: string, extra: Record<string, unknown> = {}) =>
    post("/produtos", { nome, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: loja, atual: "0" }], ...extra });
  const controle = { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true };
  const iogurte = await produto("Iogurte Natural 170 g", { controle_lote: controle });
  const detergente = await produto("Detergente Neutro 500 ml", { controle_lote: controle });
  const entrada = (item: string, quantidade: string, lote: string, validade: string) => post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: item, quantidade, lote, validade }] });
  await entrada(iogurte.id, "48", "L250128", somarDias(hoje(), 12));
  await entrada(iogurte.id, "120", "L250311", somarDias(hoje(), 34));
  await entrada(detergente.id, "6", "L240912", somarDias(hoje(), -67));

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // 1. ficha do produto: a seção «Lote e validade» com o controle e o saldo por lote
  await page.goto(`/itens/produtos/${iogurte.id}/editar`);
  await abrirParteDoItem(page, "Estoque"); // CEL-09B: no celular o cadastro é em partes
  const secao = page.locator("#s-lote");
  await expect(secao.getByRole("heading", { name: "Lote e validade" })).toBeVisible();
  await expect(secao.getByRole("switch", { name: "Controlar lote e validade" })).toHaveAttribute("aria-checked", "true");
  await expect(secao.getByLabel("Saída padrão")).toHaveValue("fefo");
  await expect(secao.getByLabel("Lote vencido")).toHaveValue("bloquear");
  const linhas = secao.getByTestId("lote-linha");
  await expect(linhas).toHaveCount(2);
  await expect(linhas.first()).toContainText("L250128");
  await expect(linhas.first()).toContainText("Próximo do vencimento");
  await expect(linhas.nth(1)).toContainText("L250311");
  await layout({ formularios: true });

  // 2. entrada com lote e validade pela tela de ajustes: sem lote, o erro aparece no campo
  await page.goto("/estoque/ajustes/novo");
  await escolherOpcaoToque(page, toque, NOME_BUSCA, "iogurte", /Iogurte Natural/);
  await definirQtdEstoque(page, celular, "Iogurte Natural 170 g", "10");
  if (celular) {
    // no celular o botão diz o que falta, leva ao campo e não abre a confirmação
    await page.getByTestId("salvar-ajuste").click();
    await expect(page.getByTestId("salvar-ajuste")).toContainText("Informe o lote de Iogurte Natural 170 g");
    await expect(page.getByLabel("Lote de Iogurte Natural 170 g", { exact: true })).toBeFocused();
    await expect(page.getByTestId("folha-confirmar-ajuste")).toHaveCount(0);
  } else {
    await salvarAjuste(page, false);
    await expect(page.getByText("Informe o lote.")).toBeVisible();
  }
  await page.getByLabel("Lote de Iogurte Natural 170 g", { exact: true }).fill("L250999");
  await page.getByLabel("Validade do lote de Iogurte Natural 170 g").fill(somarDias(hoje(), 90));
  await layout({ formularios: true });
  await salvarAjuste(page, celular);
  await expect(page.getByText(/Ajuste nº \d+ salvo/)).toBeVisible();
  const lotes = await get(`/lotes-estoque?item_id=${iogurte.id}&loja_id=${loja}`);
  expect(lotes.items.map((l: { codigo: string; saldo: string }) => `${l.codigo}=${Number(l.saldo)}`)).toEqual(["L250128=48", "L250311=120", "L250999=10"]);

  // 3. A vencer: cartões, selos e «Dar baixa» no lote vencido
  await page.goto("/estoque/lotes");
  await expect(page.getByRole("heading", { level: 1, name: celular ? "Lotes e validade" : "A vencer" })).toBeVisible();
  const resumo = page.getByTestId("resumo-lotes");
  await expect(resumo).toContainText("Vencidos");
  await expect(resumo).toContainText("1 lote");
  // no toque a tabela vira cartões: confere pelo texto da página, não pela linha da tabela
  await expect(page.getByText(/L240912/).first()).toBeVisible();
  await expect(page.getByText("Vencido", { exact: true }).first()).toBeVisible();
  await expect(page.getByText("venceu há 67 dias")).toBeVisible();
  await expect(page.getByText("Próximo do vencimento").first()).toBeVisible();
  await layout();
  if (celular) {
    await page.getByTestId("lote-vencer").filter({ hasText: "L240912" }).click();
    await page.getByRole("button", { name: "Registrar baixa como perda" }).click();
  } else {
    await page.getByRole("button", { name: /Dar baixa no lote L240912/ }).click();
  }
  const dialogo = page.getByRole("dialog", { name: celular ? "Registrar baixa como perda" : "Dar baixa como perda" });
  await expect(dialogo.getByLabel("Motivo da perda")).toHaveValue(/.+/);
  await expect(dialogo.getByLabel("Quantidade da baixa")).toHaveValue("6");
  await dialogo.getByTestId("confirmar-baixa").click();
  await expect(page.getByText("Baixa registrada como perda.")).toBeVisible();
  await expect(page.getByText(/L240912/)).toHaveCount(0);
  const det = await get(`/lotes-estoque?item_id=${detergente.id}&loja_id=${loja}`);
  expect(det.items).toHaveLength(0);

  // 4. venda: o lote sai por FEFO, dividido entre dois, e dá para escolher à mão
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Lotes", email: "cliente.lotes@nitrous.test" });
  await page.goto("/vendas/novo?completo=1");
  await escolherCliente(page, "Cliente Lotes"); // pedido em passos: o cliente vem antes dos itens
  await continuar(page);
  await escolherOpcaoToque(page, toque, NOME_BUSCA, "iogurte", /Iogurte Natural/);
  await page.getByLabel("Quantidade de Iogurte Natural 170 g").fill("60");
  const chip = page.getByTestId("lote-da-linha");
  await expect(chip).toContainText("L250128 (48) + L250311 (12)");
  await chip.click();
  const escolha = page.getByRole("dialog", { name: "Selecionar lote" });
  await expect(escolha.getByTestId("lote-opcao")).toHaveCount(3);
  await expect(escolha.getByTestId("lote-soma")).toContainText("60");
  await layout();
  // troca: 40 do primeiro e 20 do segundo
  await escolha.getByLabel("Quantidade do lote L250128").fill("40");
  await escolha.getByLabel("Quantidade do lote L250311").fill("20");
  await escolha.getByTestId("usar-lotes").click();
  await expect(chip).toContainText("L250128 (40) + L250311 (20)");
  await expect(page.getByText("Selecionado por você.")).toBeVisible();

  // 5. ajuste de saída: mudar a quantidade desfaz os lotes escolhidos e a saída volta a ser automática (FEFO)
  await page.goto("/estoque/ajustes/novo");
  if (celular) await page.getByRole("button", { name: "Saída", exact: true }).click();
  else await page.getByRole("radio", { name: /Saída/ }).click();
  await escolherOpcaoToque(page, toque, NOME_BUSCA, "iogurte", /Iogurte Natural/);
  await definirQtdEstoque(page, celular, "Iogurte Natural 170 g", "5");
  const chipSaida = page.getByTestId("escolher-lote");
  await expect(chipSaida).toContainText("automático");
  await chipSaida.click();
  const escolhaSaida = page.getByRole("dialog", { name: "Selecionar lote" });
  await escolhaSaida.getByLabel("Quantidade do lote L250311").fill("5");
  await escolhaSaida.getByLabel("Quantidade do lote L250128").fill("0");
  await escolhaSaida.getByTestId("usar-lotes").click();
  await expect(chipSaida).toContainText("L250311 (5)");
  await definirQtdEstoque(page, celular, "Iogurte Natural 170 g", "20");
  await expect(chipSaida).toContainText("automático");
  await salvarAjuste(page, celular);
  await expect(page.getByText(/Ajuste nº \d+ salvo/)).toBeVisible();
  const depois = await get(`/lotes-estoque?item_id=${iogurte.id}&loja_id=${loja}`);
  // 20 saíram por FEFO: os 48 do primeiro lote perdem 20; o segundo continua inteiro
  expect(depois.items.map((l: { codigo: string; saldo: string }) => `${l.codigo}=${Number(l.saldo)}`)).toEqual(["L250128=28", "L250311=120", "L250999=10"]);
});

// GRAVA-76: a resposta da baixa do lote se perde depois de gravada; a lista mostra o saldo do servidor e confirmar de novo não baixa outra vez.
test("baixa de lote com resposta perdida: confirmar de novo baixa uma vez só", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "lote76", empresa: "Lote Repetido E2E", nome: "Dono Lotes", base }, info);
  const celular = perfil(info).celular;
  const loja = (await get("/lojas"))[0].id as string;
  const unidades = await get("/unidades");
  const controle = { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true };
  const queijo = await post("/produtos", { nome: "Queijo repetido", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: loja, atual: "0" }], controle_lote: controle });
  await post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: queijo.id, quantidade: "6", lote: "L760001", validade: somarDias(hoje(), 12) }] }); // data-real: a validade tem de ficar à frente do dia do servidor para o lote estar «A vencer»; nada confere a data
  const lotes = async () => (await get(`/lotes-estoque?item_id=${queijo.id}&loja_id=${loja}`)).items as { saldo: string; unidade: string }[];
  const unidade = (await lotes())[0]!.unidade;

  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto("/estoque/lotes");
  const linha = celular ? page.getByTestId("lote-vencer").filter({ hasText: "L760001" }) : page.locator("tr").filter({ hasText: "L760001" });
  const saldoNaLista = (n: number) => new RegExp(`(?<![\\d,./])${n}\\s*${unidade}`, "i");
  await expect(linha).toContainText(saldoNaLista(6));
  if (celular) {
    await linha.click();
    await page.getByRole("button", { name: "Registrar baixa como perda" }).click();
  } else {
    await page.getByRole("button", { name: /Dar baixa no lote L760001/ }).click();
  }
  const dialogo = page.getByRole("dialog", { name: celular ? "Registrar baixa como perda" : "Dar baixa como perda" });
  await expect(dialogo.getByLabel("Motivo da perda")).toHaveValue(/.+/);
  await dialogo.getByLabel("Quantidade da baixa").fill("2");

  const chaves = await perderPrimeiraResposta(page, "/v1/ajustes-estoque/perdas");
  await dialogo.getByTestId("confirmar-baixa").click();
  await expect.poll(() => chaves.length).toBe(1);
  await expect(linha).toContainText(saldoNaLista(4));
  await expect(dialogo.getByTestId("confirmar-baixa")).toBeEnabled();
  await dialogo.getByTestId("confirmar-baixa").click();
  await expect(page.getByText("Baixa registrada como perda.")).toBeVisible();

  expect(chaves).toHaveLength(2);
  expect(chaves[0]).not.toBe("");
  expect(chaves[1]).toBe(chaves[0]);
  expect(Number((await lotes())[0]!.saldo)).toBe(4);
});
