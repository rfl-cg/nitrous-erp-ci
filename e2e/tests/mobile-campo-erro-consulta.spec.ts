// ROB-62: no modo campo, dois pontos de melhor esforço não eram: (1) a foto nova que não abre apagava a anterior em «Não entregue»;
// (2) o leitor sem catálogo no aparelho, com a consulta ao servidor caída, tocava o som de «produto não encontrado». Agora a foto
// anterior fica com um aviso, e o leitor diz que não conseguiu consultar (sem som de erro e sem marcar o código como desconhecido);
// com resposta vazia de verdade o fluxo de hoje continua. Computador e perfis de toque (a regra vem da janela e do toque).
import { expect, test } from "@playwright/test";
import { hoje } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { caixaParaEntregadores } from "./helpers/entregas";
import { conferirAlturaDeToque, verificaNaTela } from "./helpers/layout";
import { gtin, simularCamera } from "./helpers/leitor";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMPO } from "./helpers/tempos";

const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

test("«Não entregue»: a foto que não abre mantém a anterior e avisa", async ({ page, isMobile }, testInfo) => {
  test.setTimeout(TEMPO.varredura);
  // «Cheguei» lê o GPS: sem permissão, `lerPonto` espera o prazo inteiro antes de seguir
  await page.context().grantPermissions(["geolocation"]);
  await page.context().setGeolocation({ latitude: -12.97, longitude: -38.5, accuracy: 10 });
  // o leitor de arquivo falha sob comando (`window.__fotoFalha`): o arquivo sem imagem já derruba o `createImageBitmap` e cai nele
  await page.addInitScript(() => {
    const original = FileReader.prototype.readAsDataURL;
    FileReader.prototype.readAsDataURL = function (this: FileReader, arquivo: Blob) {
      if ((window as unknown as { __fotoFalha?: boolean }).__fotoFalha) return void setTimeout(() => this.dispatchEvent(new ProgressEvent("error")));
      return original.call(this, arquivo);
    };
  });
  const email = emailUnico("rob62.foto", testInfo);
  await cadastrarEmpresa(page, "Campo Foto ROB62", email);
  const { get, post, cabecalho } = await apiLogada(page.request, email);
  const lojaId = (await get("/lojas"))[0].id as string;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const item = (await post("/produtos", { nome: "Arroz ROB62", custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] })).id as string;
  const formas = (await get("/formas-pagamento")) as { id: string }[];
  const dia = hoje();
  const cli = (await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Foto ROB62", enderecos: [{ principal: true, logradouro: "Rua Alfa", numero: "10", bairro: "Barra", cidade: "Salvador", uf: "BA" }] })).id as string;
  await post("/vendas", { cliente_id: cli, data: dia, itens: [{ item_id: item, quantidade: "1" }], prazo_entrega: dia, parcelas: [{ vencimento: dia, valor: "10,00", forma_id: formas[0]!.id }] });
  const diego = (await post("/funcionarios", { nome: "Diego ROB62", lojas: [lojaId], acesso: { permitir: false } })).id as string;
  await caixaParaEntregadores(page.request, cabecalho, [diego]); // a venda em dinheiro vem com «Receber» marcado

  // monta a carga e chega à parada pela tela (o mesmo caminho do «Separar a carga» do mobile-campo-entregas)
  await page.goto("/campo/entregas");
  await page.getByTestId("entregas-nova").click();
  await expect(page.getByTestId("entregas-venda")).toHaveCount(1);
  await page.getByTestId("entregas-venda").first().check();
  await page.getByTestId("entregas-entregador").selectOption({ label: "Diego ROB62" });
  await page.getByTestId("entregas-separar").click();
  await expect(page.getByTestId("campo-carga")).toBeVisible();
  await page.getByTestId("separar-papel").click();
  await page.getByRole("button", { name: "Marcar todos e ir para a rota" }).click();
  await page.getByTestId("rota-sair").click();
  await page.getByTestId("parada-cheguei").first().click();
  await page.getByTestId("parada-falhou").click();
  await expect(page.getByTestId("falhou")).toBeVisible();

  const botao = page.locator(".ent-foto-btn");
  await expect(botao).toContainText("Foto da porta fechada (opcional)");
  await page.getByTestId("falhou-foto").setInputFiles({ name: "porta.png", mimeType: "image/png", buffer: PNG });
  await expect(botao).toContainText("Foto anexada · alterar");

  // a segunda foto não abre: a primeira continua anexada e a pessoa fica sabendo
  await page.evaluate(() => ((window as unknown as { __fotoFalha?: boolean }).__fotoFalha = true));
  await page.getByTestId("falhou-foto").setInputFiles({ name: "quebrada.png", mimeType: "image/png", buffer: Buffer.from("isto não é uma imagem") });
  const aviso = page.locator(".toast.erro").filter({ hasText: "Não foi possível ler a foto. Tire outra ou prossiga sem ela." });
  await expect(aviso).toHaveCount(1);
  await verificaNaTela(aviso, "aviso da foto");
  await expect(botao).toContainText("Foto anexada · alterar");
  await expect(botao).not.toContainText("Foto da porta fechada (opcional)");
  if (isMobile) {
    const alvo = await botao.boundingBox();
    conferirAlturaDeToque(alvo!.height);
  }

  // a tela segue utilizável: com a leitura de volta, uma foto nova troca a anterior sem aviso novo
  // (o aviso de erro some sozinho; espera sumir para que um aviso novo não se confunda com o antigo)
  await expect(aviso).toHaveCount(0, { timeout: 15_000 });
  await page.evaluate(() => ((window as unknown as { __fotoFalha?: boolean }).__fotoFalha = false));
  await page.getByTestId("falhou-foto").setInputFiles({ name: "porta2.png", mimeType: "image/png", buffer: PNG });
  await expect(botao).toContainText("Foto anexada · alterar");
  await expect(aviso).toHaveCount(0);
});

test("leitor sem catálogo no aparelho: consulta caída avisa sem o som de «não achou»; resposta vazia segue o fluxo de hoje", async ({ page }, testInfo) => {
  test.setTimeout(TEMPO.varredura);
  await page.addInitScript(simularCamera);
  // guarda cada oscilador do aviso sonoro: o som de erro é o grave (220 Hz), o de acerto o agudo (1040 Hz)
  await page.addInitScript(() => {
    const w = window as unknown as { __osc: OscillatorNode[] };
    w.__osc = [];
    const original = AudioContext.prototype.createOscillator;
    AudioContext.prototype.createOscillator = function (this: AudioContext) {
      const o = original.call(this);
      w.__osc.push(o);
      return o;
    };
  });
  const graves = () => page.evaluate(() => (window as unknown as { __osc: OscillatorNode[] }).__osc.filter((o) => o.frequency.value === 220).length);
  const email = emailUnico("rob62.leitor", testInfo);
  await cadastrarEmpresa(page, "Campo Leitor ROB62", email);

  // o servidor não responde ao catálogo: nem o sincronismo baixa nada, nem a consulta do leitor volta
  let consultas = 0;
  let modo: "caido" | "vazio" = "caido";
  await page.route(/\/v1\/campo\/catalogo(\?|$)/, (route) => {
    if (route.request().method() !== "GET") return route.fallback();
    consultas++;
    if (modo === "caido") return route.fulfill(respostaProblema(500));
    return route.continue(); // a conta não tem produto: resposta vazia de verdade
  });

  await page.goto("/campo");
  await page.getByTestId("campo-leitor").click();
  await expect(page.getByTestId("leitor")).toHaveAttribute("data-fase", "lendo");
  const continuo = page.getByTestId("leitor-continuo");
  if ((await continuo.getAttribute("aria-pressed")) !== "true") await continuo.click();
  await expect(continuo).toHaveAttribute("aria-pressed", "true");

  const codigo = gtin(`78962${Math.floor(Math.random() * 9000) + 1000}001`);
  const antes = consultas;
  await page.getByTestId("leitor-manual").fill(codigo);
  await page.getByTestId("leitor-manual").press("Enter");
  const status = page.locator(".cp-lc-status");
  await expect(status).toContainText("Não foi possível consultar o catálogo agora. Confira a conexão e leia novamente.");
  await verificaNaTela(status, "aviso do leitor");
  expect(consultas).toBeGreaterThan(antes);
  expect(await graves(), "sem o som de «não achou»").toBe(0);
  await expect(status).not.toContainText("não encontrado");
  await expect(page.getByText(`Código ${codigo} não encontrado no catálogo`)).toHaveCount(0);
  await expect(page.getByTestId("leitor-buscar")).toHaveCount(0);
  await expect(page.getByTestId("leitor")).toBeVisible(); // o leitor segue aberto, pronto para ler de novo

  // com a consulta de volta e nenhum produto, a resposta vazia é «não encontrado», como sempre foi
  modo = "vazio";
  await page.getByTestId("leitor-manual").fill(codigo);
  await page.getByTestId("leitor-manual").press("Enter");
  await expect(status).toContainText(`Código ${codigo} não encontrado.`);
  await expect(page.getByTestId("leitor-buscar")).toBeVisible();
  await expect.poll(graves).toBeGreaterThan(0);
});
