// Rascunhos do Modo vendedor (VC-06): vários pedidos guardados no aparelho (IndexedDB, plano §5), a validade, o resumo da lista
// e o envio ao sistema. O pedido em andamento continua sendo o carrinho (`carrinho.ts`); «Salvar rascunho» o move para cá e
// «Continuar» o traz de volta. Um rascunho por chave `rasc:<pessoa>:<loja>:<id>`: o `id` é a chave de idempotência do envio.
import { sessaoRecusada } from "../../lib/offline/sessao-recusada";
import { ApiError } from "@nitrous/api-client";
import type { Schemas } from "@nitrous/api-client";
import { useEffect } from "react";
import { criarArmazem, useArmazem } from "../../lib/store-externo";
import { brl } from "../../lib/format";
import { api, useMe } from "../../lib/session";
import { apagarLocal, exigirGravado, gravarLocal, lerLocal, listarLocal } from "../../lib/offline/armazem";
import { passageiro, daLoja, ehLojaMudou, ehSalvaEmOutraLoja, ehSuspensao, envioSuspenso, marcarSuspensao, MSG_SUSPENSO } from "../../lib/offline/envio";
import { useRede } from "../../lib/offline/rede";
import type { AssinaturaCampo, EstadoRascunho, MudancaPreco, RascunhoCampo } from "./carrinho";
import { assinaturaValida, AVISO_SEM_FOTO, enviarAssinatura, type ResultadoAssinatura } from "./assinatura";
import { hojeISO, type ClienteCampo } from "./cliente";
import { religar } from "./religar";
import { mudarRascunho, religarTodos, voltarAPronto } from "./guardados-gravacao";
import { conteudoDoRascunho, montarPedidoInput } from "./passos";
import { nomeDoDocumento, numeroDoDocumento } from "./documento";
import { aceitaFalha, confirmado, depoisDoEnvio, destinoNoCarregar, ehPronto, mesmaVersao, mesmoPedido, pontosDe, textoTotalMudou, textoTotalSistema, totalDe } from "./guardados-regras";
import { textoMudanca } from "./fila-campo-regras";
import { catalogoEmDia, precosMudaram } from "./precos-mudaram";
import { lerRegras } from "../../lib/offline/leituras";
import { comPromocoes, type LinhaCampo } from "./carrinho-calculo";

// TEST-94: as regras puras (validade, resumo da lista, rótulos, o que o aparelho apaga ao abrir) moram em `guardados-regras.ts`, que carrega no Node
// (sem React, IndexedDB nem `session`); daqui saem as mesmas exportações de sempre.
export { AVISO_DIAS, casaFiltro, ehPronto, filtrarRascunhos, FILTROS_RASCUNHO, HISTORICO_DIAS, porDia, pontosDe, precisaAssinarDeNovo, resumirLista, rotuloEstado, textoCopiaRascunho, textoDias, textoTotalMudou, totalDe, validade, type FiltroRascunho, type ResumoLista, type Validade } from "./guardados-regras";

// ---------- Armazém de rascunhos ----------

type Dono = { user_id: string; loja_id: string };
type Estado = { chave: string | null; carregado: boolean; itens: RascunhoCampo[] };

const prefixo = (d: Dono) => `rasc:${d.user_id}:${d.loja_id}:`;
const chaveItem = (r: RascunhoCampo) => `${prefixo(r)}${r.id}`;
const chaveDono = (d: Dono) => `${d.user_id}:${d.loja_id}`;

const armazem = criarArmazem<Estado>({ chave: null, carregado: false, itens: [] });
const publicar = armazem.definir;
const recente = (a: RascunhoCampo, b: RascunhoCampo) => b.mexido_em.localeCompare(a.mexido_em);

let geracao = 0;
async function carregar(dono: Dono) {
  const chave = chaveDono(dono);
  if (armazem.obter().chave === chave && armazem.obter().carregado) return;
  const minha = ++geracao;
  publicar({ chave, carregado: false, itens: [] });
  const todos = await listarLocal<RascunhoCampo>(prefixo(dono));
  if (minha !== geracao) return; // trocou de loja enquanto lia
  const agora = Date.now();
  const itens: RascunhoCampo[] = [];
  for (const r of todos) {
    if (!r || r.user_id !== dono.user_id || r.loja_id !== dono.loja_id || !Array.isArray(r.linhas)) continue;
    const destino = destinoNoCarregar(r, agora, emVoo.has(r.id));
    if (destino === "apagar") {
      void apagarLocal(chaveItem(r));
      continue;
    }
    // «enviando» sem envio em curso: o app fechou no meio. Voltar a «pronto» é seguro, porque o reenvio repete a mesma chave.
    if (destino === "voltar_a_pronto") {
      // ROB-109: se o aparelho não gravar, o disco segue «enviando» e a próxima abertura repete a volta (veja `voltarAPronto`)
      const { volta, gravado } = voltarAPronto(r, chaveItem(r));
      // enquanto o disco não confirma, vale a tela: senão a trava do envio veria «enviando» e recusaria o «pronto»
      soNaTela.add(r.id);
      void gravado.then((ok) => ok && soNaTela.delete(r.id));
      itens.push(volta);
    } else itens.push(r);
  }
  publicar({ chave, carregado: true, itens: itens.sort(recente) });
}

/**
 * Guarda (ou atualiza) um rascunho no aparelho. Sem `estado`, vale «pronto» se der para enviar e «rascunho» se não.
 * `exigir` (ROB-90): quem diz à pessoa «guardado» ou «na fila» passa `true` e recebe `ArmazemIndisponivel` se o aparelho não gravou (a lista em
 * memória não muda). Sem ele (envios em segundo plano, que já aconteceram no sistema) a falha de gravação segue calada, como sempre.
 */
export async function guardar(r: RascunhoCampo, estado?: EstadoRascunho, exigir = false): Promise<RascunhoCampo> {
  const novo: RascunhoCampo = { ...r, estado: estado ?? (ehPronto(r) ? "pronto" : "rascunho") };
  const gravou = await gravarLocal(chaveItem(novo), novo);
  if (exigir) exigirGravado(gravou, "o pedido");
  marcarGravado(novo.id, gravou);
  mostrar(novo);
  return novo;
}

/** Põe o rascunho gravado na lista em memória (se ela é a do dono dele). */
function mostrar(novo: RascunhoCampo) {
  if (armazem.obter().chave === chaveDono(novo)) publicar({ ...armazem.obter(), itens: [novo, ...armazem.obter().itens.filter((x) => x.id !== novo.id)].sort(recente) });
}

/** Os que só estão na tela: o aparelho não conseguiu gravar (sem espaço ou sem armazém). */
const soNaTela = new Set<string>();
const marcarGravado = (id: string, gravou: boolean) => void (gravou ? soNaTela.delete(id) : soNaTela.add(id));

/** `mudarRascunho` com a cópia da tela e a lista em memória em dia. */
async function trocarGuardado(r: RascunhoCampo, f: (atual: RascunhoCampo | undefined) => RascunhoCampo | null) {
  const { novo, gravou } = await mudarRascunho(chaveItem(r), f, () => ({ copia: armazem.obter().itens.find((x) => x.id === r.id), soNaTela: soNaTela.has(r.id) }));
  if (!novo) return;
  marcarGravado(novo.id, gravou);
  mostrar(novo);
}

export async function remover(r: RascunhoCampo) {
  await apagarLocal(chaveItem(r));
  soNaTela.delete(r.id);
  tirarDaLista(r);
}

function tirarDaLista(r: RascunhoCampo) {
  if (armazem.obter().chave === chaveDono(r)) publicar({ ...armazem.obter(), itens: armazem.obter().itens.filter((x) => x.id !== r.id) });
}

/** A lista estava atrás do aparelho (outra aba, ou um segundo toque): mostra o que há lá, ou tira o cartão. */
async function atualizarDoAparelho(r: RascunhoCampo) {
  if (soNaTela.has(r.id)) return;
  const disco = await lerLocal<RascunhoCampo>(chaveItem(r));
  if (disco) mostrar(disco);
  else tirarDaLista(r);
}

export function useRascunhos(ligado = true) {
  const { data: me } = useMe();
  const dono = me ? { user_id: me.user_id, loja_id: me.loja_atual.id } : null;
  const chave = dono ? chaveDono(dono) : null;
  const e = useArmazem(armazem);
  useEffect(() => {
    if (dono && ligado) void carregar(dono);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o dono; o objeto dono muda a cada render
  }, [chave, ligado]);
  const meu = !!chave && e.chave === chave;
  const itens = meu ? e.itens : [];
  return {
    carregado: meu && e.carregado,
    rascunhos: itens.filter((r) => r.estado !== "enviado"),
    enviados: itens.filter((r) => r.estado === "enviado"),
  };
}

/** Há sinal? Sem ele «Enviar ao sistema» põe o pedido na fila (VC-08); o estado é o mesmo do ícone do topo (`lib/offline/rede`). */
export const useOnline = () => useRede().online;

/** Aba que a lista abre da próxima vez (depois de enviar, «No sistema»). */
let abaPedida: "rascunhos" | "sistema" | null = null;
export const pedirAba = (a: "rascunhos" | "sistema") => void (abaPedida = a);
/** Lê a aba pedida sem consumi-la: a renderização pode se repetir (Suspense, StrictMode) e a segunda não pode perder o pedido. */
export const abaInicial = () => abaPedida ?? "rascunhos";
/**
 * O que a lista mostra ao abrir depois de fechar um pedido: a folha «Pedido assinado» (VU-04) do rascunho `assinado`, ou o cartão
 * «Pedido enviado» (VU-12) de `cartao`, na aba onde o pedido está. Só na memória: fechar o app não perde nada, a lista avisa o que falta.
 * `codigo`: o do gerente, aplicado na revisão, para o «Enviar agora» da folha. Nunca vai para o aparelho.
 */
export type Fecho = { assinado?: string; codigo?: string; cartao?: CartaoPedido };
/** `focar`: o foco vai ao cartão uma vez (o envio veio de um botão que sumiu da tela, na revisão ou na folha). */
export type CartaoPedido = { id: string; aba: "rascunhos" | "sistema"; focar?: boolean };
let fechoPedido: Fecho = {};
export const pedirFecho = (f: Fecho) => void (fechoPedido = f);
export const fechoInicial = () => fechoPedido;
/** Chamada depois de a tela montar: a aba e o fecho pedidos valem para uma abertura só. */
export const abaConsumida = () => {
  abaPedida = null;
  fechoPedido = {};
};

// ---------- Envio ----------

export type Resultado =
  /** `aviso`: o pedido já estava no sistema com outro conteúdo (o envio anterior chegou e a resposta se perdeu). */
  | { tipo: "ok"; pedido: Schemas["Pedido"]; assinatura?: ResultadoAssinatura; aviso?: string }
  /** O sistema recusou (422 e afins): nada foi criado; os pontos voltam para a revisão. */
  | { tipo: "revisar"; campos: Record<string, string>; mensagem: string; linhas?: LinhaCampo[]; mudancas?: MudancaPreco[]; total_sistema?: number }
  /** Sem rede ou falha do servidor: nada se perde, tenta de novo depois. `largado`: quem pediu desistiu antes do envio e nada foi mandado. */
  /** `outraLoja`: a sessão está em outra loja que a do pedido (TROCA-LOJA-63): nada foi mandado e ele espera a loja dele. */
  /** `suspenso`: o sistema suspendeu os envios (SEG-77): o pedido vai para a fila e sobe sozinho quando voltar. */
  | { tipo: "rede"; mensagem: string; largado?: boolean; outraLoja?: boolean; suspenso?: boolean };

/** `aindaVale`: perguntado logo antes do `POST /orcamentos`; `false` = não mandar (o pedido saiu da fila ou mudou enquanto se conferia). */
export type OpcoesEnvio = { vendedorId?: string; codigoGerente?: string; aindaVale?: () => Promise<boolean> };

/** Envios em curso por rascunho: um segundo toque (ou o lote junto com o botão do cartão) espera o mesmo envio em vez de começar outro. */
const emVoo = new Map<string, { versao: string; envio: Promise<Resultado> }>();

/** Nada foi mandado: a pessoa descartou ou mudou o pedido antes de ele sair. */
const LARGOU = { tipo: "rede" as const, mensagem: "O pedido foi descartado ou alterado: nada foi enviado.", largado: true };

const espera = (ms: number) => new Promise((ok) => setTimeout(ok, ms));

const SEM_RESPOSTA = { tipo: "rede" as const, mensagem: "O sistema não respondeu. Tente novamente em instantes." };
const SUSPENSO = { tipo: "rede" as const, mensagem: MSG_SUSPENSO, suspenso: true };

type Conferido = { conferencia: Schemas["ConferenciaCampo"] } | Extract<Resultado, { tipo: "revisar" | "rede" }>;

/** O corpo do envio do rascunho, com o id dele (um rascunho vira um pedido só) e a descrição do que o vendedor pode mudar. */
const corpoDoRascunho = (r: RascunhoCampo, o: OpcoesEnvio, data: string, totalConfirmado?: number) => ({
  offline_id: r.id,
  offline_conteudo: conteudoDoRascunho(r, o.vendedorId),
  ...montarPedidoInput(r, data, o.codigoGerente, totalConfirmado),
  vendedor_id: o.vendedorId,
});

/**
 * campo-54: `POST /campo/conferir` do rascunho, sem gravar. Vai sem as parcelas (elas somam o total do aparelho, e com outro total
 * o sistema recusaria pela soma antes de dizer quanto calcula): se o rascunho já virou pedido, volta o pedido.
 */
async function conferirRascunho(r: RascunhoCampo, o: OpcoesEnvio): Promise<Conferido> {
  const corpo = { ...corpoDoRascunho(r, o, r.data_envio ?? hojeISO()), condicao: "sem" as const, parcelas: [] };
  // CEL-05: a venda é conferida pelas regras da venda; sem o parâmetro, pelas do orçamento do app de campo
  const params = r.documento === "venda" ? { query: { etapa: "venda" as const } } : undefined;
  try {
    return { conferencia: await api.call(api.client.POST("/campo/conferir", { body: corpo, params, headers: daLoja(r.loja_id) })) };
  } catch (e) {
    if (!(e instanceof ApiError)) return { tipo: "rede", mensagem: "Sem conexão com o sistema." };
    if (ehLojaMudou(e)) return { tipo: "rede", mensagem: e.message, outraLoja: true };
    if (ehSuspensao(e)) return SUSPENSO;
    // a conferência não grava: não há «envio em andamento» (409) a esperar
    if (passageiro(e.status, { sessao: sessaoRecusada() })) return SEM_RESPOSTA;
    return { tipo: "revisar", campos: e.fields, mensagem: e.message };
  }
}

/** O sistema recusou o próprio rascunho (já virou um pedido, excluído ou diferente): nenhuma outra conferência do aparelho vale. */
const rascunhoRecusado = (r: { campos: Record<string, string> }) => "offline_id" in r.campos;

/**
 * O pedido está no sistema. A assinatura (VC-07) só sobe se o documento é um orçamento, o mesmo que o cliente assinou (o mesmo conteúdo e o mesmo
 * total); senão fica «assinar de novo». Se o envio falhar, fica guardada para tentar de novo.
 */
async function noSistema(r: RascunhoCampo, pedido: Schemas["Pedido"], mesmoConteudo: boolean): Promise<Resultado> {
  const assinado = mesmoConteudo && Math.abs(Number(pedido.total) - totalDe(r)) < 0.005;
  const sobe = pedido.etapa !== "venda" && !!r.assinatura && !r.assinatura.enviada && assinaturaValida(r);
  const assinatura = !sobe ? undefined : assinado ? await enviarAssinatura(pedido.id, r.cliente?.nome ?? "Cliente", r.assinatura!, pedido.assinatura.hash_atual, r.loja_id) : ("alterado" as const);
  const aviso = mesmoConteudo ? (assinatura === "ok_sem_foto" ? AVISO_SEM_FOTO : undefined) : `Este pedido já havia sido enviado como ${nomeDoDocumento(pedido.etapa)} nº ${numeroDoDocumento(pedido) ?? ""}, com total de ${brl(Number(pedido.total))}. As alterações posteriores neste aparelho não foram enviadas: confira no sistema.`;
  return { tipo: "ok", pedido, assinatura, aviso };
}

/**
 * Antes de pôr um rascunho em «Para conferir»: ele já virou pedido? `null` = não. Sem resposta, `rede`: o rascunho fica como está;
 * recusa do próprio rascunho (o pedido dele foi excluído), a recusa.
 */
export async function pedidoJaEnviado(r: RascunhoCampo, vendedorId?: string): Promise<Resultado | null> {
  const c = await conferirRascunho(r, { vendedorId });
  if ("conferencia" in c) return c.conferencia.enviado ? noSistema(r, c.conferencia.enviado, !!c.conferencia.enviado_igual) : null;
  return c.tipo === "rede" || rascunhoRecusado(c) ? c : null;
}

/**
 * campo-54: o sistema é perguntado antes de tudo, então nada vai para «Para conferir» sem saber se o rascunho já virou pedido. Depois:
 * a promoção que o vendedor mostrou ainda é a de hoje? e o total que o sistema cobraria é o mostrado? Uma recusa volta daqui mesmo,
 * sem o envio (um código de gerente errado gasta uma tentativa só).
 */
async function executar(r: RascunhoCampo, o: OpcoesEnvio): Promise<Resultado> {
  const c = await conferirRascunho(r, o);
  if (!("conferencia" in c) && (c.tipo === "rede" || rascunhoRecusado(c))) return c;
  if ("conferencia" in c && c.conferencia.enviado) return noSistema(r, c.conferencia.enviado, !!c.conferencia.enviado_igual);
  const escopo = { user_id: r.user_id, loja_id: r.loja_id };
  const data = r.data_envio ?? hojeISO();
  // melhor-esforço: sem as regras não há o que comparar no aparelho; o total do sistema, abaixo, vale do mesmo jeito
  const regras = await lerRegras(escopo).catch(() => undefined);
  const linhas = comPromocoes(r.linhas, regras, data);
  const antes = totalDe(r);
  const agora = totalDe({ ...r, linhas });
  if (Math.abs(agora - antes) >= 0.005) return { tipo: "revisar", campos: {}, mensagem: textoTotalMudou(antes, agora), linhas };
  if (!("conferencia" in c)) return c;

  const sistema = Number(c.conferencia.total);
  let confirmado: number | undefined;
  if (Math.abs(sistema - antes) >= 0.005) {
    const mudancas = (await catalogoEmDia(escopo)) ? await precosMudaram(escopo, r.linhas) : [];
    // sem preço novo para aplicar, um total que o vendedor já viu (aqui ou na revisão) está confirmado
    if (mudancas.length || r.total_sistema === undefined || Math.abs(sistema - r.total_sistema) >= 0.005) {
      return { tipo: "revisar", campos: {}, mensagem: [...mudancas.map(textoMudanca), textoTotalSistema(antes, sistema)].join(" "), mudancas: mudancas.length ? mudancas : undefined, total_sistema: sistema };
    }
    confirmado = sistema;
  }
  const corpo = corpoDoRascunho(r, o, data, confirmado);
  const caminho = (r.documento === "venda" ? "/vendas" : "/orcamentos") as "/orcamentos"; // o mesmo corpo e a mesma resposta
  for (let tentativa = 0; ; tentativa++) {
    if (o.aindaVale && !(await o.aindaVale())) return LARGOU;
    try {
      // `Idempotency-Key` = id do rascunho (W-04): repetir nunca duplica o orçamento
      // o momento da confirmação vai no cabeçalho: um sistema de versão anterior o ignora, em vez de recusar o pedido
      const pedido = await api.call(api.client.POST(caminho, { body: corpo, params: { header: { "Idempotency-Key": r.id, "X-Confirmado-Em": r.confirmado_em } }, headers: daLoja(r.loja_id) }));
      marcarSuspensao(false); // antes da assinatura: se ela for suspensa, o aviso volta por ela
      return noSistema(r, pedido, true);
    } catch (e) {
      if (!(e instanceof ApiError)) return { tipo: "rede", mensagem: "Sem conexão com o sistema." };
      if (ehLojaMudou(e)) return { tipo: "rede", mensagem: e.message, outraLoja: true };
      if (ehSuspensao(e)) return SUSPENSO;
      // 409: o mesmo envio ainda está rodando; não é erro, é esperar e perguntar de novo (a resposta guardada volta)
      if (e.status === 409 && !ehSalvaEmOutraLoja(e) && tentativa < 3) {
        await espera(1200 * (tentativa + 1));
        continue;
      }
      if (!ehSalvaEmOutraLoja(e) && passageiro(e.status, { emAndamento: true, sessao: sessaoRecusada() })) return SEM_RESPOSTA;
      return { tipo: "revisar", campos: e.fields, mensagem: e.message };
    }
  }
}

/** `POST /v1/orcamentos` (ou `/v1/vendas`) com a chave de idempotência. Não grava nada no aparelho: quem chama decide o que fazer com o resultado. */
export function enviarPedido(r: RascunhoCampo, o: OpcoesEnvio): Promise<Resultado> {
  const versao = `${r.mexido_em}\n${conteudoDoRascunho(r, o.vendedorId)}`;
  const atual = emVoo.get(r.id);
  if (atual?.versao === versao) return atual.envio;
  // outra versão do mesmo pedido ainda no ar (saiu da fila e foi corrigida): espera por ela e confere de novo, sem herdar a resposta dela
  const meu = () => executar(r, o);
  const envio: Promise<Resultado> = (atual ? atual.envio.then(meu, meu) : meu()).finally(() => {
    if (emVoo.get(r.id)?.envio === envio) emVoo.delete(r.id);
  });
  emVoo.set(r.id, { versao, envio });
  return envio;
}

/** O rascunho depois de um envio: «No sistema» com o número, «Para conferir» com os pontos, ou de volta a «Pronto». Não grava. */
function comResultado(r: RascunhoCampo, res: Resultado): RascunhoCampo {
  if (res.tipo === "ok") {
    // `hash_servidor`: o documento como o sistema o criou (o que o cliente assinou); as tentativas seguintes de subir o traço o usam como `hash_esperado`
    const subiu = res.assinatura === "ok" || res.assinatura === "ok_sem_foto";
    const assinatura = r.assinatura && { ...r.assinatura, foto: res.assinatura === "ok" ? undefined : r.assinatura.foto, hash_servidor: res.pedido.assinatura.hash_atual, enviada: subiu || undefined, conflito: res.assinatura === "alterado" || undefined };
    const documento = res.pedido.etapa === "venda" ? ("venda" as const) : undefined;
    return { ...r, documento, estado: "enviado", assinatura, numero: numeroDoDocumento(res.pedido), pedido_id: res.pedido.id, total_enviado: Number(res.pedido.total), enviado_em: new Date().toISOString(), erros: undefined, aviso_envio: res.aviso, aguarda_aprovacao: res.pedido.aviso_aprovacao ? true : undefined };
  }
  if (res.tipo === "revisar") return { ...r, estado: "precisa_revisao", linhas: res.linhas ?? r.linhas, erros: pontosDe(res), mudancas: res.mudancas, total_sistema: res.total_sistema };
  return { ...r, estado: ehPronto(r) ? "pronto" : "rascunho", erros: [res.mensagem] };
}

export function aplicarResultado(r: RascunhoCampo, res: Resultado): Promise<RascunhoCampo> {
  const novo = comResultado(r, res);
  return guardar(novo, novo.estado);
}

/**
 * Só grava por cima do rascunho que foi lido: o descartado não volta e o corrigido não é sobrescrito. `false`: já não é o mesmo.
 * Com `novo` nulo só confere (a trava logo antes de mandar).
 */
export async function gravarSeForOLido(lido: RascunhoCampo, novo: RascunhoCampo | null, vale = mesmaVersao): Promise<boolean> {
  let mesmo = false;
  await trocarGuardado(lido, (atual) => ((mesmo = vale(atual, lido)) ? novo : null));
  return mesmo;
}

/** A recusa de um pedido da fila: `false` quando a pessoa já o descartou, tirou da fila ou corrigiu (a recusa não vale mais). */
export const recusarSeForOLido = (lido: RascunhoCampo, res: Extract<Resultado, { tipo: "revisar" }>) => gravarSeForOLido(lido, comResultado(lido, res));

/** O pedido entrou no sistema. Devolve o aviso, se a pessoa tinha descartado ou mudado o pedido com ele já a caminho. */
export async function registrarEnvio(lido: RascunhoCampo, res: Extract<Resultado, { tipo: "ok" }>): Promise<string | undefined> {
  let aviso: string | undefined;
  await trocarGuardado(lido, (atual) => {
    const d = depoisDoEnvio(atual, lido, comResultado(lido, res));
    aviso = d.aviso;
    return d.grava;
  });
  return aviso;
}

/** Envia um rascunho guardado: marca «Enviando», manda e grava o resultado. */
export async function enviarGuardado(r: RascunhoCampo, o: OpcoesEnvio): Promise<Resultado> {
  const base: RascunhoCampo = { ...confirmado(r), data_envio: r.data_envio ?? hojeISO(), erros: undefined, estado: "enviando" };
  // descartado ou mudado enquanto esperava a vez (o lote manda um por um): não sai
  if (!(await gravarSeForOLido(r, base))) {
    await atualizarDoAparelho(r);
    return LARGOU;
  }
  const res = await enviarPedido(base, { ...o, aindaVale: () => gravarSeForOLido(base, null, mesmoPedido) });
  if (res.tipo === "ok") return { ...res, aviso: (await registrarEnvio(base, res)) ?? res.aviso };
  // recusa ou rede: só no pedido que foi mandado, e nunca por cima de «No sistema» ou «Na fila»
  await gravarSeForOLido(base, comResultado(base, res), aceitaFalha);
  return res;
}

/** `suspensos`: os que ficaram por enviar porque o sistema suspendeu os envios (SEG-77); quem chamou os põe na fila. */
export type ResumoLote = { ok: number; revisar: number; parou: boolean; avisos: string[]; suspensos?: RascunhoCampo[] };

/** Envia os prontos, um por vez e na ordem; para na primeira falha de rede (os que faltam seguem «Pronto»). */
export async function enviarProntos(prontos: RascunhoCampo[], o: OpcoesEnvio): Promise<ResumoLote> {
  const out: ResumoLote = { ok: 0, revisar: 0, parou: false, avisos: [] };
  const emOrdem = [...prontos].sort((a, b) => a.mexido_em.localeCompare(b.mexido_em));
  for (const [i, r] of emOrdem.entries()) {
    const res = await enviarGuardado(r, o);
    if (res.tipo === "ok") {
      out.ok++;
      if (res.aviso) out.avisos.push(res.aviso);
    } else if (res.tipo === "revisar") out.revisar++;
    else if (res.suspenso) {
      out.suspensos = emOrdem.slice(i);
      break;
    } else if (res.outraLoja) {
      out.avisos.push(res.mensagem);
      break;
    } else if (!res.largado) {
      out.parou = true;
      break;
    }
  }
  return out;
}

/**
 * Troca o cliente provisório pelo do sistema nos rascunhos guardados do dono (VC-08), no armazém e na lista em memória. Lança `ArmazemIndisponivel`
 * se o aparelho não gravou alguma troca (ROB-109): o cadastro do cliente fica na fila e a troca se repete na próxima rodada.
 */
export const religarNosGuardados = (dono: Dono, deId: string, para: ClienteCampo, aviso?: string) => trocarNosGuardados(dono, (r) => religar(r, deId, para, aviso));

/** A mesma troca para qualquer mudança nos rascunhos guardados do dono: `trocar` devolve o rascunho novo, ou `null` para deixar como está. */
export async function trocarNosGuardados(dono: Dono, trocar: (r: RascunhoCampo) => RascunhoCampo | null) {
  const todos = await listarLocal<RascunhoCampo>(prefixo(dono));
  await religarTodos(todos, trocar, chaveItem, mostrar);
}

/** Orçamentos que já subiram mas cuja assinatura ainda não (sem rede na hora): tenta de novo. Devolve quantas subiram agora. */
export function reenviarAssinaturas(dono?: Dono): Promise<number> {
  // uma rodada por vez: a lista que abre e o motor do campo podem pedir juntos
  return (subindoAssinaturas ??= subirAssinaturas(dono).finally(() => (subindoAssinaturas = undefined)));
}

let subindoAssinaturas: Promise<number> | undefined;

async function subirAssinaturas(dono?: Dono): Promise<number> {
  if (dono) await carregar(dono);
  let n = 0;
  for (const r of armazem.obter().itens.filter((x) => x.estado === "enviado" && x.pedido_id && x.assinatura && !x.assinatura.enviada && !x.assinatura.conflito && assinaturaValida(x))) {
    const a = r.assinatura!;
    // sem o hash que o cliente viu (rascunho enviado por uma versão antiga) não dá para provar o que ele assinou: pede assinar de novo
    const res = a.hash_servidor ? await enviarAssinatura(r.pedido_id!, r.cliente?.nome ?? "Cliente", a, a.hash_servidor, r.loja_id) : "alterado";
    if (res === "depois") continue;
    const subiu = res === "ok" || res === "ok_sem_foto";
    await guardar({ ...r, assinatura: { ...a, foto: res === "ok" ? undefined : a.foto, enviada: subiu || undefined, conflito: res === "alterado" || undefined }, ...(res === "ok_sem_foto" ? { aviso_envio: AVISO_SEM_FOTO } : {}) }, "enviado");
    if (subiu) n++;
  }
  return n;
}

/** Colhe de novo: o traço sobe com o hash do documento que acabou de ser mostrado ao cliente, no nome do cliente do orçamento. */
export async function assinarDeNovo(r: RascunhoCampo, a: AssinaturaCampo, hashDoDocumento: string, cliente: string): Promise<ResultadoAssinatura> {
  const res = await enviarAssinatura(r.pedido_id!, cliente || "Cliente", a, hashDoDocumento, r.loja_id);
  // SEG-77: envio suspenso: o traço novo fica guardado e sobe sozinho quando o sistema voltar
  if (res === "depois" && envioSuspenso()) await guardar({ ...r, assinatura: { ...a, hash_servidor: hashDoDocumento, enviada: undefined, conflito: undefined } }, "enviado");
  // recusada a foto, ela fica no aparelho até a pessoa salvar e dispensar o aviso
  if (res === "ok" || res === "ok_sem_foto") await guardar({ ...r, assinatura: { ...a, foto: res === "ok" ? undefined : a.foto, enviada: true, hash_servidor: hashDoDocumento }, ...(res === "ok_sem_foto" ? { aviso_envio: AVISO_SEM_FOTO } : {}) }, "enviado");
  return res;
}
