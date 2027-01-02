// Sincronização do Modo vendedor sem sinal (VC-08), em cima da fila do LX-00a (`lib/offline/fila`).
// A fila guarda dois tipos de item, sempre nesta ordem (a ordem de entrada):
//   «cliente»  POST /campo/clientes  o cadastro feito sem sinal; o servidor confere o CPF/CNPJ antes de criar
//   «pedido»   POST /orcamentos      o pedido (o corpo é montado do rascunho na hora de subir, com o cliente já ligado)
// A `Idempotency-Key` do cliente é o id provisório; a do pedido é o id do rascunho, então repetir a rodada nunca duplica nada.
// Regras:
//  - pedido de cliente novo espera o cliente subir (fica na fila, sem gastar tentativa);
//  - cliente cujo CPF/CNPJ já existe NÃO é criado: o item vira «precisa decidir», com o cadastro existente ao lado; o vendedor
//    escolhe «usar o cadastro existente» (religa os pedidos) ou, só se a empresa aceita documento repetido, «criar mesmo assim»;
//  - o servidor recusou o pedido (4xx): o rascunho volta como «precisa de revisão» com os pontos e NUNCA é descartado;
//  - preço que mudou no sistema desde a venda: o servidor não compara preço (ele confia no que o vendedor mostrou ao cliente), então o
//    campo compara com o catálogo que acabou de sincronizar e devolve o pedido para conferir, com «preço mudou de X para Y»;
//  - a assinatura sobe depois do pedido, encadeada (`enviarPedido`), e se falhar tenta de novo ao abrir a lista.
import type { Schemas } from "@nitrous/api-client";
import { useEffect, useState } from "react";
import { criarArmazem, useArmazem } from "../../lib/store-externo";
import { colecao, exigirGravado, lerLocal, type Escopo } from "../../lib/offline/armazem";
import { ItemForaDaFila } from "../../lib/offline/armazem-erro";
import { clientesLocais } from "../../lib/offline/clientes";
import { daLoja, envioFalhou, envioSuspenso } from "../../lib/offline/envio";
import { aoMudarFila, enviarHttp, filaCampo, type Enviador, type Envio, type ItemFila } from "../../lib/offline/fila";
import { api } from "../../lib/session";
import type { LinhaCampo, RascunhoCampo } from "./carrinho";
import { religarNoCarrinho } from "./carrinho";
import { comPromocoes } from "./carrinho-calculo";
import { lerRegras } from "../../lib/offline/leituras";
import { deResumo, hojeISO, type ClienteCampo } from "./cliente";
import { enviarPedido, gravarSeForOLido, guardar, pedidoJaEnviado, recusarSeForOLido, registrarEnvio, religarNosGuardados, trocarNosGuardados, type Resultado, pontosDe } from "./guardados";
import { religar } from "./religar";
import { catalogoEmDia, precosAtuais, precosMudaram, valorDe } from "./precos-mudaram";
import { enviarCheckout, enviarVisita } from "./rota-envio";
import { enviarContagem } from "./contagem-fila";
import { confirmado } from "./guardados-regras";
import { nomeDoDocumento, numeroDoDocumento } from "./documento";
import { checkinNaFila, deInput, descarteDoCheckin, inputDaFila, paraConferirSemCliente, resumoFila, semOCliente, textoMudanca } from "./fila-campo-regras";
import { novoId } from "../../lib/id";
import { n2 } from "../../lib/numeros";
import { enviarExecucao, soltarVisitaDosRascunhos } from "./exec-local";
import { apagarRascunhoDitado, enviarDitadoDaFila } from "./visita-ditada";

type PessoaResumo = Schemas["PessoaResumo"];
type PessoaInput = Schemas["PessoaInput"];

export { checkinNaFila };
// TEST-94: `resumoFila` e `textoMudanca` moram em `fila-campo-regras.ts` (carrega no Node); daqui saem as mesmas exportações de sempre.
export { resumoFila, textoMudanca };

export type CorpoClienteFila = { temp_id: string; input: Schemas["ClienteCampoInput"] };
/** `precisa_codigo`: o vendedor tinha digitado o código do gerente, que NÃO vai para o aparelho (o IndexedDB não é cofre): ele só vive na memória da aba. */
export type CorpoPedidoFila = { rascunho_id: string; vendedor_id?: string; precisa_codigo?: boolean };

// O código do gerente de pedidos que estão na fila vive só aqui, na memória desta aba (por rascunho). Se a aba fechar antes de o pedido
// subir, o pedido vira «precisa de revisão» e o vendedor digita o código de novo na revisão: ele nunca é gravado no aparelho.
const codigosNaMemoria = new Map<string, string>();
/** O que o item «cliente» guarda quando o servidor achou o mesmo CPF/CNPJ. */
export type DadosDuplicado = { existente: PessoaResumo; pode_criar_mesmo_assim: boolean; temp_id: string };

const chaveRascunho = (e: Escopo, id: string) => `rasc:${e.user_id}:${e.loja_id}:${id}`;
const chaveDono = (e: Escopo) => `${e.user_id}:${e.loja_id}`;
const ehProvisorio = (id: string | undefined) => !!id && id.startsWith("tmp-");

// ---------- Resultados da última sincronização (a folha «Sinal de volta») ----------

export type TipoResultado = "enviado" | "cliente" | "ligado" | "revisao";
export type ResultadoSincronia = { id: string; em: string; tipo: TipoResultado; titulo: string; detalhe: string; rascunho_id?: string };

const resultados = criarArmazem<ResultadoSincronia[]>([]);
let donoResultados = "";
const publicarResultados = resultados.definir;
const meusResultados = (e: Escopo) => colecao<ResultadoSincronia[]>("meta", e);

async function anotar(e: Escopo, r: Omit<ResultadoSincronia, "id" | "em">) {
  await carregarResultados(e);
  const lista = [...resultados.obter().filter((x) => !(r.rascunho_id && x.rascunho_id === r.rascunho_id)), { ...r, id: novoId(), em: new Date().toISOString() }];
  publicarResultados(lista);
  void meusResultados(e).gravar("sync-resultados", lista);
}

async function carregarResultados(e: Escopo) {
  if (donoResultados === chaveDono(e)) return;
  donoResultados = chaveDono(e);
  publicarResultados((await meusResultados(e).ler("sync-resultados")) ?? []);
}

/** O vendedor viu e fechou a folha: o que subiu sai da lista. */
export async function limparResultados(e: Escopo) {
  donoResultados = chaveDono(e);
  publicarResultados([]);
  await meusResultados(e).apagar("sync-resultados");
}

export function useResultados(e: Escopo | undefined): ResultadoSincronia[] {
  const chave = e ? chaveDono(e) : "";
  useEffect(() => {
    if (e) void carregarResultados(e);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o escopo; o objeto `e` muda a cada render
  }, [chave]);
  const todos = useArmazem(resultados);
  return donoResultados === chave ? todos : [];
}

/** A fila do dono, atualizada a cada mudança (a faixa, o contador da aba e a folha leem daqui). */
export function useFila(e: Escopo | undefined): ItemFila[] {
  const [itens, setItens] = useState<ItemFila[]>([]);
  const chave = e ? chaveDono(e) : "";
  useEffect(() => {
    if (!e) return setItens([]);
    let vivo = true;
    const ler = () => void filaCampo(e).listar().then((l) => vivo && setItens(l));
    ler();
    const solta = aoMudarFila(ler);
    return () => {
      vivo = false;
      solta();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o escopo; o objeto `e` muda a cada render
  }, [chave]);
  return itens;
}

// ---------- Entrar na fila ----------

/** Pede ao navegador para não apagar os dados do aparelho (iOS e Android podem limpá-los quando falta espaço). */
function pedirPersistencia() {
  try {
    void navigator.storage?.persist?.();
  } catch {
    // melhor-esforço: sem a API: só não pede
  }
}

/** «Enviar ao sistema» sem sinal: o pedido vira «Na fila» e sobe sozinho, em ordem, quando o sinal voltar. Repetir não duplica. */
export async function enfileirarPedido(e: Escopo, r: RascunhoCampo, o: { vendedorId?: string; codigoGerente?: string } = {}): Promise<RascunhoCampo> {
  const f = filaCampo(e);
  if (o.codigoGerente) codigosNaMemoria.set(r.id, o.codigoGerente);
  const ja = (await f.listar()).some((i) => i.tipo === "pedido" && i.idempotency_key === r.id);
  // ROB-90: a fila grava PRIMEIRO. Se o aparelho não guardou, `enfileirar` lança e o rascunho NÃO vira «Na fila» (o código do gerente sai da memória).
  if (!ja) {
    try {
      await f.enfileirar({ tipo: "pedido", metodo: "POST", caminho: r.documento === "venda" ? "/vendas" : "/orcamentos", corpo: { rascunho_id: r.id, vendedor_id: o.vendedorId, precisa_codigo: o.codigoGerente ? true : undefined } satisfies CorpoPedidoFila, idempotency_key: r.id });
    } catch (x) {
      codigosNaMemoria.delete(r.id);
      throw x;
    }
    pedirPersistencia();
  }
  // só agora o rascunho passa a «Na fila»: o motor que acordou com o item novo lê o rascunho depois desta gravação (a transação de escrita nasce antes da leitura dele)
  return guardar({ ...confirmado(r), erros: undefined, mudancas: undefined }, "na_fila", true);
}

/** Tira o pedido da fila (para corrigir ou descartar): nada sobe. */
export async function tirarDaFila(e: Escopo, rascunhoId: string) {
  codigosNaMemoria.delete(rascunhoId);
  const f = filaCampo(e);
  for (const i of await f.listar()) if (i.tipo === "pedido" && i.idempotency_key === rascunhoId) await f.descartar(i.id);
}

/** Cadastro de cliente feito sem sinal: devolve o cliente provisório (id `tmp-…`) que o pedido usa até o cadastro subir. */
export async function enfileirarCliente(e: Escopo, input: PessoaInput): Promise<ClienteCampo> {
  const chave = novoId();
  const temp_id = `tmp-${chave}`;
  await filaCampo(e).enfileirar({ tipo: "cliente", metodo: "POST", caminho: "/campo/clientes", corpo: { temp_id, input: inputDaFila(input) } satisfies CorpoClienteFila, idempotency_key: chave });
  pedirPersistencia();
  return deInput(temp_id, input);
}

/** Os clientes cadastrados sem sinal que ainda não subiram (aparecem na escolha de cliente, marcados como novos). */
export async function clientesProvisorios(e: Escopo): Promise<ClienteCampo[]> {
  return (await filaCampo(e).listar())
    .filter((i) => i.tipo === "cliente")
    .map((i) => {
      const c = i.corpo as CorpoClienteFila;
      return deInput(c.temp_id, c.input);
    });
}

// ---------- Subir ----------

/** Cliente provisório vira o do sistema: nos rascunhos, no pedido em andamento e no cache de clientes do aparelho. */
async function ligarCliente(e: Escopo, tempId: string, para: ClienteCampo, aviso?: string) {
  await religarNosGuardados(e, tempId, para, aviso);
  await religarNoCarrinho(e, (r) => religar(r, tempId, para, aviso));
}

const emLocal = (p: PessoaResumo): Schemas["CampoCliente"] => ({
  id: p.id,
  codigo: p.codigo,
  tipo_pessoa: p.tipo_pessoa,
  nome: p.nome,
  razao_social: p.razao_social,
  documento: p.documento,
  documento_formatado: p.documento_formatado,
  telefone: p.telefone,
  celular: p.celular,
  bairro: "",
  cidade: p.cidade,
  uf: p.uf,
  vendedor_id: p.vendedor_id,
  criado_em: p.criado_em,
  atualizado_em: p.criado_em,
});

async function enviarCliente(e: Escopo, item: ItemFila): Promise<Envio> {
  const c = item.corpo as CorpoClienteFila;
  try {
    const r = await api.call(api.client.POST("/campo/clientes", { body: c.input, params: { header: { "Idempotency-Key": item.idempotency_key } }, headers: daLoja(e.loja_id) }));
    if (r.criado && r.cliente) {
      await ligarCliente(e, c.temp_id, deResumo(r.cliente));
      await clientesLocais(e).gravar(r.cliente.id, emLocal(r.cliente));
      await anotar(e, { tipo: "cliente", titulo: `${c.input.nome} · cliente novo`, detalhe: "Cadastrado no sistema." });
      return { ok: true };
    }
    if (r.existente) {
      const dados: DadosDuplicado = { existente: r.existente, pode_criar_mesmo_assim: r.pode_criar_mesmo_assim, temp_id: c.temp_id };
      return { ok: false, rede: false, status: 200, mensagem: "Já existe um cliente com este CPF/CNPJ.", dados };
    }
    return { ok: false, rede: false, status: 200, mensagem: "O sistema respondeu algo inesperado ao cadastrar o cliente." };
  } catch (x) {
    return envioFalhou(x);
  }
}

/** Escolha segura do vendedor: o pedido passa a apontar para o cadastro que já existe, e o cadastro feito sem sinal sai da fila. Nada é fundido nem alterado no sistema. */
export async function usarCadastroExistente(e: Escopo, item: ItemFila) {
  const d = item.dados as DadosDuplicado;
  const c = item.corpo as CorpoClienteFila;
  const aviso = "Cliente já existia no sistema (mesmo CPF/CNPJ): pedido vinculado ao cadastro existente.";
  await ligarCliente(e, c.temp_id, deResumo(d.existente), aviso);
  await clientesLocais(e).gravar(d.existente.id, emLocal(d.existente));
  await anotar(e, { tipo: "ligado", titulo: `${c.input.nome} · cliente novo`, detalhe: "Já existia no sistema (mesmo CPF/CNPJ). Pedido vinculado ao cadastro existente." });
  await filaCampo(e).descartar(item.id);
  await subirFilaDoCampo(e); // os pedidos que esperavam este cliente já podem subir (a falha sobe até quem chamou: ROB-104)
}

/** Só quando a empresa aceita documento repetido: manda de novo pedindo para criar outro cadastro (chave nova, porque o corpo mudou). */
export async function criarClienteMesmoAssim(e: Escopo, item: ItemFila) {
  const c = item.corpo as CorpoClienteFila;
  await filaCampo(e).atualizar(item.id, { corpo: { ...c, input: { ...c.input, criar_mesmo_assim: true } }, idempotency_key: novoId(), estado: "pendente", erro: undefined, dados: undefined, proxima_em: 0 });
  await subirFilaDoCampo(e); // ROB-104: a falha sobe até quem chamou, em vez de rejeição solta
}

// ---------- O que o sistema recusou e o vendedor resolve: cadastro de cliente e check-in ----------

/** Os pedidos deste aparelho que esperam o cadastro feito sem sinal: os guardados e o pedido em andamento (com itens). */
export async function pedidosDoCliente(e: Escopo, tempId: string): Promise<{ guardados: number; emAndamento: boolean }> {
  let guardados = 0;
  let emAndamento = false;
  await trocarNosGuardados(e, (r) => {
    if (r.cliente?.id === tempId && r.estado !== "enviado") guardados++;
    return null; // só conta
  });
  await religarNoCarrinho(e, (r) => {
    emAndamento = r.cliente?.id === tempId && r.linhas.length > 0;
    return null;
  });
  return { guardados, emAndamento };
}

/**
 * «Corrigir» o cadastro que o sistema recusou: o mesmo item volta à fila com os dados novos (chave nova, porque o corpo mudou) e os pedidos
 * que esperavam por ele passam a mostrar o nome e o documento corrigidos. A posição na fila não muda: o cliente continua subindo antes deles.
 */
export async function corrigirClienteDaFila(e: Escopo, item: ItemFila, input: PessoaInput): Promise<ClienteCampo> {
  const c = item.corpo as CorpoClienteFila;
  const corpo: CorpoClienteFila = { temp_id: c.temp_id, input: inputDaFila(input) };
  const gravou = await filaCampo(e).atualizar(item.id, { corpo, idempotency_key: novoId(), estado: "pendente", erro: undefined, dados: undefined, proxima_em: 0 });
  // outra aba pode já ter enviado ou descartado o item: aí o problema não é o aparelho
  if (!gravou && !(await filaCampo(e).listar()).some((i) => i.id === item.id)) throw new ItemForaDaFila();
  exigirGravado(gravou, "o cadastro do cliente");
  const cliente = deInput(c.temp_id, input);
  await ligarCliente(e, c.temp_id, cliente);
  return cliente;
}

/**
 * «Descartar» o cadastro que o sistema recusou. Os pedidos que esperavam por ele NÃO são apagados: saem da fila e vão para «Para conferir»
 * sem cliente. Primeiro os pedidos (se o aparelho não gravar, nada é descartado), depois a fila.
 */
export async function descartarCliente(e: Escopo, item: ItemFila) {
  const { temp_id } = item.corpo as CorpoClienteFila;
  const agora = new Date().toISOString();
  const mudados: RascunhoCampo[] = [];
  await trocarNosGuardados(e, (r) => {
    if (r.cliente?.id !== temp_id || r.estado === "enviado") return null;
    const novo = paraConferirSemCliente(r, agora);
    mudados.push(novo);
    return novo;
  });
  await religarNoCarrinho(e, (r) => (r.cliente?.id === temp_id ? semOCliente(r) : null));
  // o cadastro e os pedidos dele saem da fila juntos (os pedidos continuam em «Para conferir»)
  const semCliente = new Set(mudados.map((r) => r.id));
  exigirGravado(await filaCampo(e).transformar((itens) => ({ apaga: [item.id, ...itens.filter((i) => i.tipo === "pedido" && semCliente.has(i.idempotency_key)).map((i) => i.id)] })), "o envio");
  for (const r of mudados) {
    codigosNaMemoria.delete(r.id);
    await anotar(e, { tipo: "revisao", titulo: "Pedido sem cliente", detalhe: `Precisa de revisão: ${r.erros![0]}`, rascunho_id: r.id });
  }
}

/** O que depende do check-in que ainda está no aparelho. */
export async function dependentesDoCheckin(e: Escopo, item: ItemFila) {
  const { id } = item.corpo as { id: string };
  const fila = await filaCampo(e).listar();
  const da = (i: ItemFila) => (i.corpo as { visita_id?: string }).visita_id === id;
  return {
    checkout: fila.some((i) => i.tipo === "checkout" && da(i)),
    fala: fila.some((i) => i.tipo === "visita_ditada" && da(i)),
    execucao: fila.some((i) => i.tipo === "execucao" && da(i)),
  };
}

/** «Descartar» o check-in recusado: o check-out e a fala da mesma visita saem junto; a execução no ponto de venda fica, sem a visita. */
export async function descartarCheckin(e: Escopo, item: ItemFila) {
  const { id } = item.corpo as { id: string };
  await soltarVisitaDosRascunhos(e, id); // primeiro o que fica: se o aparelho não gravar, nada é descartado
  exigirGravado(await filaCampo(e).transformar((itens) => descarteDoCheckin(itens, item, novoId)), "o envio");
  await apagarRascunhoDitado(e, id);
}

// Preço que mudou ---------------------------------------------------------------------------------------------------------------------

/** «Usar os preços novos»: as linhas que mudaram passam a valer o preço de hoje (a assinatura, se houver, pede refazer, como em qualquer mudança). */
export async function usarPrecosNovos(e: Escopo, r: RascunhoCampo): Promise<RascunhoCampo> {
  const linhas: LinhaCampo[] = [];
  for (const l of r.linhas) {
    const m = r.mudancas?.find((x) => x.item_id === l.item_id && x.variacao === l.variacao);
    const atuais = m ? await precosAtuais(e, l) : null;
    const novo = valorDe(atuais, l.tabela_id);
    linhas.push(m && atuais && novo !== undefined ? { ...l, precos: atuais, valor_unit: n2(novo) } : l);
  }
  // melhor-esforço: sem as regras as linhas seguem com a promoção de antes e o envio confere o total
  const regras = await lerRegras(e).catch(() => undefined);
  return guardar({ ...r, linhas: comPromocoes(linhas, regras, r.data_envio ?? hojeISO()), mudancas: undefined, erros: undefined });
}

// O pedido ------------------------------------------------------------------------------------------------------------------------------

/** Nada foi mandado: a pessoa descartou, tirou da fila ou mudou o pedido. */
const LARGADO: Envio = { ok: true, largado: true };

/** Largar o item só se o pedido saiu da fila. Ainda «Na fila», mas mudado (outra aba religou o cliente): fica para a próxima rodada. */
const largar = async (e: Escopo, rascunhoId: string): Promise<Envio> =>
  (await lerLocal<RascunhoCampo>(chaveRascunho(e, rascunhoId)))?.estado === "na_fila" ? { ok: false, espera: true } : LARGADO;

/** Põe o pedido da fila em «Para conferir»; `false` quando ele já não é o que a fila leu. */
const paraConferir = (r: RascunhoCampo, erros: string[], extras: Partial<RascunhoCampo> = {}) => gravarSeForOLido(r, { ...r, ...extras, erros, estado: "precisa_revisao" });

async function enviarPedidoDaFila(e: Escopo, item: ItemFila): Promise<Envio> {
  const corpo = item.corpo as CorpoPedidoFila;
  // item gravado por uma versão que guardava o código do gerente no aparelho: apaga o código e passa a pedi-lo de novo
  if ("codigo_gerente" in (corpo as object)) {
    const { codigo_gerente: _apaga, ...resto } = corpo as CorpoPedidoFila & { codigo_gerente?: string };
    await filaCampo(e).atualizar(item.id, { corpo: { ...resto, precisa_codigo: true } satisfies CorpoPedidoFila });
  }
  let r = await lerLocal<RascunhoCampo>(chaveRascunho(e, corpo.rascunho_id));
  // o vendedor tirou da fila, corrigiu ou descartou: não há o que subir
  if (!r || r.estado !== "na_fila") return LARGADO;
  if (ehProvisorio(r.cliente?.id)) {
    const espera = (await filaCampo(e).listar()).some((i) => i.tipo === "cliente" && (i.corpo as CorpoClienteFila).temp_id === r!.cliente!.id);
    if (espera) return { ok: false, espera: true };
    if (!(await paraConferir(r, ["O cadastro do cliente novo não foi encontrado. Selecione o cliente novamente."]))) return largar(e, corpo.rascunho_id);
    await anotar(e, { tipo: "revisao", titulo: r.cliente?.nome ?? "Pedido", detalhe: "Precisa de revisão: o cadastro do cliente novo não foi encontrado.", rascunho_id: r.id });
    return { ok: true, recusado: true };
  }
  if (!(await catalogoEmDia(e))) return envioSuspenso() ? { ok: false, suspenso: true } : { ok: false, rede: true };
  const mudou = await precosMudaram(e, r.linhas);
  // o código do gerente não está gravado: se o pedido precisava dele e a aba foi fechada desde então, o vendedor digita de novo na revisão
  const codigo = codigosNaMemoria.get(r.id);
  const faltaCodigo = !!corpo.precisa_codigo && !codigo;
  // antes de «Para conferir»: o envio anterior pode ter chegado, com a resposta perdida
  if (mudou.length || faltaCodigo) {
    const ja = await pedidoJaEnviado(r, corpo.vendedor_id);
    if (ja?.tipo === "rede") return ja.outraLoja ? { ok: false, espera: true } : ja.suspenso ? { ok: false, suspenso: true } : { ok: false, rede: true };
    if (ja?.tipo === "ok") return enviado(e, r, ja);
    if (ja) return recusado(e, r, ja);
  }
  if (mudou.length) {
    if (!(await paraConferir(r, mudou.map(textoMudanca), { mudancas: mudou }))) return largar(e, corpo.rascunho_id);
    await anotar(e, { tipo: "revisao", titulo: r.cliente?.nome ?? "Pedido", detalhe: `Precisa de revisão: ${mudou.length === 1 ? textoMudanca(mudou[0]) : `o preço de ${mudou.length} itens foi alterado (${textoMudanca(mudou[0])})`}`, rascunho_id: r.id });
    return { ok: true, recusado: true };
  }
  // o dia do orçamento fica fixo desde a primeira tentativa (a repetição tem o mesmo corpo); vencimento no passado vai para hoje (L11)
  if (!r.data_envio) {
    const comDia = { ...r, data_envio: hojeISO() };
    if (!(await gravarSeForOLido(r, comDia))) return largar(e, corpo.rascunho_id);
    r = comDia;
  }
  if (faltaCodigo) {
    if (!(await paraConferir(r, ["Este pedido precisa do código do gerente. Abra a revisão e digite o código para enviar."]))) return largar(e, corpo.rascunho_id);
    await anotar(e, { tipo: "revisao", titulo: r.cliente?.nome ?? "Pedido", detalhe: "Precisa de revisão: falta o código do gerente (ele não é salvo no aparelho).", rascunho_id: r.id });
    return { ok: true, recusado: true };
  }
  const lido = r;
  // a conferência e o catálogo demoram: antes do POST, o pedido ainda é o que está guardado e o item ainda está na fila?
  const aindaVale = async () => (await gravarSeForOLido(lido, null)) && (await filaCampo(e).aindaNaFila(item));
  const res = await enviarPedido(lido, { vendedorId: corpo.vendedor_id, codigoGerente: codigo, aindaVale });
  if (res.tipo === "rede") return res.largado ? largar(e, corpo.rascunho_id) : res.outraLoja ? { ok: false, espera: true } : res.suspenso ? { ok: false, suspenso: true } : { ok: false, rede: true };
  return res.tipo === "ok" ? enviado(e, r, res) : recusado(e, r, res);
}

/** O sistema recusou o pedido da fila: ele sai dela para «Para conferir» e a fila segue. */
async function recusado(e: Escopo, r: RascunhoCampo, res: Extract<Resultado, { tipo: "revisar" }>): Promise<Envio> {
  codigosNaMemoria.delete(r.id);
  if (!(await recusarSeForOLido(r, res))) return largar(e, r.id);
  await anotar(e, { tipo: "revisao", titulo: r.cliente?.nome ?? "Pedido", detalhe: `Precisa de revisão: ${pontosDe(res).join(" ")}`, rascunho_id: r.id });
  return { ok: true, recusado: true };
}

/** O pedido da fila está no sistema. */
async function enviado(e: Escopo, r: RascunhoCampo, res: Extract<Resultado, { tipo: "ok" }>): Promise<Envio> {
  codigosNaMemoria.delete(r.id);
  const aviso = await registrarEnvio(r, res);
  await anotar(e, { tipo: "enviado", titulo: r.cliente?.nome ?? "Pedido", detalhe: aviso ?? res.aviso ?? `Enviado como ${nomeDoDocumento(res.pedido.etapa)} nº ${numeroDoDocumento(res.pedido) ?? ""}`, rascunho_id: r.id });
  return { ok: true };
}

/** O enviador da fila do campo: cadastro de cliente, pedido e check-in de visita (LX-05) têm regra própria; qualquer outro item sobe como estava (LX-00a). */
export const enviadorCampo =
  (e: Escopo): Enviador =>
  async (item) => {
    if (item.tipo === "cliente") return enviarCliente(e, item);
    if (item.tipo === "pedido") return enviarPedidoDaFila(e, item);
    if (item.tipo === "entrega") return (await import("../../lib/offline/entregas")).enviarEntrega(e)(item); // LX-07: carregado só quando há entrega na fila
    if (item.tipo === "visita") return enviarVisita(item);
    if (item.tipo === "checkout") return checkinNaFila(await filaCampo(e).listar(), item) ? { ok: false, espera: true } : enviarCheckout(item);
    if (item.tipo === "execucao" || item.tipo === "execucao-foto") return enviarExecucao(e, item); // CRM de campo, fase 3: execução no ponto de venda e fotos (exec-local.ts)
    if (item.tipo === "visita_ditada") return enviarDitadoDaFila(e, item); // CRM-G08: a fala do check-out gravada sem sinal (visita-ditada.ts)
    if (item.tipo === "contagem") return enviarContagem(item); // LX-08: leitura da contagem de estoque (contagem-fila.ts)
    if (item.tipo === "visita") return enviarVisita(item);
    if (item.tipo === "prospeccao") {
      try {
        await api.call(api.client.POST("/campo/prospeccoes", { body: item.corpo as Schemas["ProspeccaoInput"], headers: daLoja(e.loja_id) }));
        return { ok: true };
      } catch (erro) {
        return envioFalhou(erro);
      }
    }
    return enviarHttp(item);
  };

/**
 * ROB-104: UMA rodada da fila do campo, sempre com o `enviadorCampo` (sem ele o pedido, a contagem e o cliente subiriam como HTTP cru).
 * Devolve a promessa, que REJEITA se o enviador lança: quem chama decide o aviso (`avisarFalhaDaSubida`) ou deixa a falha subir.
 * O motor (`lib/offline/motor.ts`) segue com o `.catch` mudo porque repete sozinho.
 */
export const subirFilaDoCampo = async (e: Escopo): Promise<void> => {
  await filaCampo(e).processar(enviadorCampo(e));
};
