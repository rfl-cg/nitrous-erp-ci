import { expect, test, type Locator, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { campoBusca, escolherOpcaoToque } from "./helpers/campos";
import { adicionarAoPedido, continuar, escolherCliente, folhaPag, noCelular } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// A11Y-29: grupos de opção pelo teclado (WAI-ARIA): setas, Home e End mudam a opção e levam o foco junto, e só a marcada
// fica na ordem do Tab. Cobre um grupo do formulário de venda e os do pagamento do Modo vendedor. Onde escolher age ou
// apaga (gerar as parcelas, trocar de vista, o tipo de pessoa), a seta só leva o foco e Enter ou Espaço escolhem.
// O arquivo se chama `mobile-…` para rodar também nos perfis de toque (tablet com teclado).

async function preparar(page: Page, prefixo: string, info: Parameters<typeof emailUnico>[1]) {
  const email = emailUnico(prefixo, info);
  await cadastrarEmpresa(page, `Opções Teclado ${prefixo}`, email, { nome: "Admin Opções" });
  const { cabecalho: h, post } = await apiLogada(page.request, email);
  const lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
  const tabelas = (await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[];
  await post("/produtos", { nome: "Produto A11Y29", custo: "6,00", precos: [{ tabela_id: tabelas.find((t) => t.padrao)!.id, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente A11Y29" });
}

/** A opção tem o foco, está marcada e é a única do grupo na ordem do Tab. */
async function marcadaComFoco(grupo: Locator, opcao: Locator) {
  await expect(opcao).toBeFocused();
  await expect(opcao).toHaveAttribute("aria-checked", "true");
  await expect(opcao).toHaveAttribute("tabindex", "0");
  await expect(grupo.locator('[role="radio"][tabindex="0"]')).toHaveCount(1);
}

test("formulário de venda: setas, Home e End na condição de pagamento", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await preparar(page, "a11y.opcao.venda", info);
  const { toque } = perfil(info);
  await page.goto("/orcamentos/novo?completo=1");
  await expect(campoBusca(page, toque, "Cliente")).toBeVisible();
  await escolherCliente(page, "Cliente A11Y29");
  await continuar(page);
  await escolherOpcaoToque(page, toque, "Buscar produto por nome, código ou leitor", "Produto A11Y29", /Produto A11Y29/);
  await continuar(page); // passo 3: pagamento

  const grupo = page.getByRole("radiogroup", { name: "Condição de pagamento" });
  const avista = grupo.getByRole("radio", { name: /À vista/ });
  const parcelado = grupo.getByRole("radio", { name: /Parcelado/ });
  await expect(avista).toHaveAttribute("tabindex", "0");
  await expect(parcelado).toHaveAttribute("tabindex", "-1");
  await avista.focus();
  await page.keyboard.press("ArrowRight"); // sem parcelas, escolher «Parcelado» as gera: a seta só leva o foco
  await expect(parcelado).toBeFocused();
  await expect(parcelado).toHaveAttribute("aria-checked", "false");
  await expect(avista).toHaveAttribute("aria-checked", "true");
  await page.keyboard.press("Enter");
  await marcadaComFoco(grupo, parcelado);
  await expect(page.getByLabel("Valor da parcela 1", { exact: true })).toBeVisible();
  await page.keyboard.press("ArrowRight"); // dá a volta
  await marcadaComFoco(grupo, avista);
  await page.keyboard.press("ArrowDown");
  await marcadaComFoco(grupo, parcelado);
  await page.keyboard.press("ArrowUp");
  await marcadaComFoco(grupo, avista);
  await page.keyboard.press("End");
  await marcadaComFoco(grupo, parcelado);
  await page.keyboard.press("Home");
  await marcadaComFoco(grupo, avista);
  await page.keyboard.press("Tab"); // a outra opção não entra na ordem do Tab
  await expect(grupo.locator(":focus")).toHaveCount(0);
  await page.keyboard.press("Shift+Tab");
  await expect(avista).toBeFocused();
});

test("cadastro de cliente: a seta no tipo de pessoa não apaga o CNPJ com letras nem o órgão público", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("a11y.opcao.pessoa", info);
  await cadastrarEmpresa(page, "Opções Teclado Pessoa", email, { nome: "Admin Opções" });
  const { post } = await apiLogada(page.request, email);
  const { id } = await post("/clientes", { tipo_pessoa: "PJ", nome: "Órgão A11Y29", razao_social: "Órgão A11Y29", documento: "12ABC34501DE35", orgao_publico: true, tipo_contribuinte: 9 });
  await page.goto(`/cadastros/clientes/${id}/editar`);

  const grupo = page.getByRole("radiogroup", { name: "Tipo de cliente" });
  const pf = grupo.getByRole("radio", { name: /Pessoa física/ });
  const pj = grupo.getByRole("radio", { name: /Pessoa jurídica/ });
  const orgao = page.getByRole("switch", { name: "Entidade da administração pública" });
  await expect(pj).toHaveAttribute("aria-checked", "true");
  await expect(orgao).toBeChecked();
  await pj.focus();
  await page.keyboard.press("ArrowLeft");
  await expect(pf).toBeFocused();
  await expect(pf).toHaveAttribute("aria-checked", "false");
  await expect(pj).toHaveAttribute("aria-checked", "true");
  await expect(page.getByTestId("documento")).toHaveValue(/ABC/);
  await expect(orgao).toBeChecked();
  await page.keyboard.press(" "); // Espaço escolhe, como o clique
  await marcadaComFoco(grupo, pf);
});

test("Modo vendedor: as setas no pagamento, sem a seta abrir a vista das parcelas", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await preparar(page, "a11y.opcao.campo", info);
  await adicionarAoPedido(page, "Produto A11Y29");
  await page.goto("/campo/pedido");
  if (noCelular(page)) return setasNoPagamentoCelular(page);
  await page.getByTestId("campo-pagamento-card").click();
  const f = folhaPag(page);
  await expect(f).toBeVisible();

  const formas = f.getByRole("radiogroup", { name: "Forma de pagamento" });
  const forma = (tipo: string) => formas.getByTestId(`campo-pag-forma-${tipo}`);
  await expect(forma("pix")).toHaveAttribute("aria-checked", "true");
  await forma("pix").focus();
  await page.keyboard.press("ArrowRight");
  await marcadaComFoco(formas, forma("boleto"));
  await page.keyboard.press("Home");
  await marcadaComFoco(formas, forma("pix"));
  await page.keyboard.press("ArrowRight"); // CEL-05: só boleto e cartão de crédito têm prazo
  await marcadaComFoco(formas, forma("boleto"));

  const quando = f.getByRole("radiogroup", { name: "Prazo de pagamento" });
  const q = (chave: string) => quando.getByTestId(`campo-pag-quando-${chave}`);
  await q("avista").focus();
  await page.keyboard.press("ArrowDown");
  await marcadaComFoco(quando, q("dias15"));
  await page.keyboard.press("ArrowDown");
  await marcadaComFoco(quando, q("dias30"));
  await page.keyboard.press("ArrowDown"); // «Parcelado» recebe o foco, sem marcar nem trocar de vista
  await expect(q("parcelado")).toBeFocused();
  await expect(q("parcelado")).toHaveAttribute("aria-checked", "false");
  await expect(q("dias30")).toHaveAttribute("aria-checked", "true");
  await expect(f).toBeVisible();
  await page.keyboard.press("ArrowDown");
  await marcadaComFoco(quando, q("outra"));
  await page.keyboard.press("ArrowDown"); // dá a volta
  await marcadaComFoco(quando, q("avista"));
  await page.keyboard.press("End");
  await marcadaComFoco(quando, q("outra"));
  await page.keyboard.press("ArrowUp");
  await expect(q("parcelado")).toBeFocused();
  await page.keyboard.press("Enter"); // Enter escolhe e abre as parcelas

  const parcelas = page.getByRole("radiogroup", { name: "Número de parcelas" });
  const vezes = (n: number) => parcelas.getByTestId(`campo-pag-parcelas-${n}`);
  await expect(vezes(2)).toHaveAttribute("aria-checked", "true");
  await vezes(2).focus();
  await page.keyboard.press("ArrowRight");
  await marcadaComFoco(parcelas, vezes(3));
  await page.keyboard.press("End");
  await marcadaComFoco(parcelas, vezes(12));
});

/** No celular (CEL-05) a forma e o vencimento ficam na própria etapa, e as parcelas só abrem pelo botão «Alterar parcelas». */
async function setasNoPagamentoCelular(page: Page) {
  await page.getByRole("textbox", { name: "Buscar cliente por nome, CNPJ ou telefone" }).waitFor();
  await page.getByTestId("campo-cliente-linha").first().click();
  const formas = page.getByRole("radiogroup", { name: "Forma de pagamento" });
  const forma = (tipo: string) => formas.getByTestId(`campo-pag-forma-${tipo}`);
  await forma("pix").focus();
  await page.keyboard.press("ArrowRight");
  await marcadaComFoco(formas, forma("boleto"));
  await page.keyboard.press("Home");
  await marcadaComFoco(formas, forma("pix"));
  await page.keyboard.press("ArrowRight"); // só boleto e cartão de crédito têm prazo
  await marcadaComFoco(formas, forma("boleto"));

  const prazos = page.getByRole("radiogroup", { name: "Vencimento" });
  const opcoes = prazos.getByRole("radio");
  const ultima = (await opcoes.count()) - 1;
  expect(ultima).toBeGreaterThan(1);
  await opcoes.first().focus();
  await page.keyboard.press("ArrowDown");
  await marcadaComFoco(prazos, opcoes.nth(1));
  await page.keyboard.press("End");
  await marcadaComFoco(prazos, opcoes.nth(ultima));
  await page.keyboard.press("ArrowDown"); // dá a volta
  await marcadaComFoco(prazos, opcoes.first());
  await expect(page.getByRole("dialog")).toHaveCount(0); // a seta nunca abre as parcelas
}
