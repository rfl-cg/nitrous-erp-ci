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
import { colecao, lerLocal, type Escopo } from "../../lib/offline/armazem";
import { clientesLocais } from "../../lib/offline/clientes";
import { itensLocais } from "../../lib/offline/catalogo";
import { sincronizarCatalogoDoServidor } from "../../lib/offline/buscas-api";
import { envioFalhou } from "../../lib/offline/envio";
import { aoMudarFila, enviarHttp, filaCampo, type Enviador, type Envio, type ItemFila } from "../../lib/offline/fila";
import { api } from "../../lib/session";
import type { LinhaCampo, MudancaPreco, RascunhoCampo } from "./carrinho";
import { religarNoCarrinho } from "./carrinho";
import { comPromocoes } from "./carrinho-calculo";
import { lerRegras } from "../../lib/offline/leituras";
import { deResumo, hojeISO, type ClienteCampo } from "./cliente";
import { aplicarResultado, enviarPedido, guardar, religarNosGuardados } from "./guardados";
import { religar } from "./religar";
import { enviarCheckout, enviarVisita } from "./rota-envio";
import { enviarContagem } from "./contagem-fila";
import { deInput, inputDaFila, resumoFila, textoMudanca } from "./fila-campo-regras";
import { novoId } from "../../lib/id";
import { n2, parseNum } from "../../lib/numeros";
import { enviarExecucao } from "./exec-local";
import { enviarDitadoDaFila } from "./visita-ditada";

type PessoaResumo = Schemas["PessoaResumo"];
type PessoaInput = Schemas["PessoaInput"];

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
      await f.enfileirar({ tipo: "pedido", metodo: "POST", caminho: "/orcamentos", corpo: { rascunho_id: r.id, vendedor_id: o.vendedorId, precisa_codigo: o.codigoGerente ? true : undefined } satisfies CorpoPedidoFila, idempotency_key: r.id });
    } catch (x) {
      codigosNaMemoria.delete(r.id);
      throw x;
    }
    pedirPersistencia();
  }
  // só agora o rascunho passa a «Na fila»: o motor que acordou com o item novo lê o rascunho depois desta gravação (a transação de escrita nasce antes da leitura dele)
  return guardar({ ...r, erros: undefined, mudancas: undefined }, "na_fila", true);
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
    const r = await api.call(api.client.POST("/campo/clientes", { body: c.input, params: { header: { "Idempotency-Key": item.idempotency_key } } }));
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
  const aviso = "Cliente já existia no sistema (mesmo CPF/CNPJ): pedido ligado ao cadastro existente.";
  await ligarCliente(e, c.temp_id, deResumo(d.existente), aviso);
  await clientesLocais(e).gravar(d.existente.id, emLocal(d.existente));
  await anotar(e, { tipo: "ligado", titulo: `${c.input.nome} · cliente novo`, detalhe: "Já existia no sistema (mesmo CPF/CNPJ). Pedido ligado ao cadastro existente." });
  await filaCampo(e).descartar(item.id);
  await subirFilaDoCampo(e); // os pedidos que esperavam este cliente já podem subir (a falha sobe até quem chamou: ROB-104)
}

/** Só quando a empresa aceita documento repetido: manda de novo pedindo para criar outro cadastro (chave nova, porque o corpo mudou). */
export async function criarClienteMesmoAssim(e: Escopo, item: ItemFila) {
  const c = item.corpo as CorpoClienteFila;
  await filaCampo(e).atualizar(item.id, { corpo: { ...c, input: { ...c.input, criar_mesmo_assim: true } }, idempotency_key: novoId(), estado: "pendente", erro: undefined, dados: undefined, proxima_em: 0 });
  await subirFilaDoCampo(e); // ROB-104: a falha sobe até quem chamou, em vez de rejeição solta
}

// Preço que mudou ---------------------------------------------------------------------------------------------------------------------

type Preco = Schemas["PrecoTabelaVenda"];

/** Preços da tabela da linha hoje, segundo o catálogo que o aparelho acabou de sincronizar (null: item que não está mais no catálogo). */
async function precosAtuais(e: Escopo, l: LinhaCampo): Promise<Preco[] | null> {
  const item = await itensLocais(e).ler(l.pai_id ?? l.item_id);
  if (!item) return null;
  return l.pai_id && l.pai_id !== l.item_id ? (item.variacoes.find((v) => v.item_id === l.item_id)?.precos ?? null) : item.precos;
}

const valorDe = (ps: Preco[] | null | undefined, tabela: string) => ps?.find((p) => p.tabela_id === tabela)?.valor;

/**
 * Linhas cujo preço mudou no sistema desde que o vendedor as montou. Só conta quem usou o preço da tabela: preço digitado à mão
 * (diferente do que a tabela mostrava na hora) foi escolha do vendedor e segue como está.
 */
export async function precosMudaram(e: Escopo, linhas: LinhaCampo[]): Promise<MudancaPreco[]> {
  const out: MudancaPreco[] = [];
  for (const l of linhas) {
    if (!l.tabela_id) continue;
    const antes = valorDe(l.precos, l.tabela_id);
    if (antes === undefined || Math.abs((parseNum(l.valor_unit) || 0) - Number(antes)) > 0.004) continue;
    const agora = valorDe(await precosAtuais(e, l), l.tabela_id);
    if (agora !== undefined && Math.abs(Number(agora) - Number(antes)) > 0.004) out.push({ item_id: l.item_id, variacao: l.variacao, nome: l.variacao ? `${l.nome} ${l.variacao}` : l.nome, de: String(antes), para: String(agora), tabela_id: l.tabela_id });
  }
  return out;
}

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

let catalogoFrescoEm = 0;
/** O catálogo do aparelho acabou de ser conferido com o sistema? O preço só se compara com um catálogo em dia: sem isso o pedido espera (sem gastar tentativa de recusa). */
async function catalogoEmDia(e: Escopo): Promise<boolean> {
  if (Date.now() - catalogoFrescoEm < 20_000) return true;
  try {
    await sincronizarCatalogoDoServidor(e);
    catalogoFrescoEm = Date.now();
    return true;
  } catch {
    // melhor-esforço: sem sinal ou catálogo indisponível: o pedido espera na fila (rede: true) e tenta de novo
    return false;
  }
}

async function enviarPedidoDaFila(e: Escopo, item: ItemFila): Promise<Envio> {
  const corpo = item.corpo as CorpoPedidoFila;
  // item gravado por uma versão que guardava o código do gerente no aparelho: apaga o código e passa a pedi-lo de novo
  if ("codigo_gerente" in (corpo as object)) {
    const { codigo_gerente: _apaga, ...resto } = corpo as CorpoPedidoFila & { codigo_gerente?: string };
    await filaCampo(e).atualizar(item.id, { corpo: { ...resto, precisa_codigo: true } satisfies CorpoPedidoFila });
  }
  let r = await lerLocal<RascunhoCampo>(chaveRascunho(e, corpo.rascunho_id));
  // o vendedor tirou da fila, corrigiu ou descartou: não há o que subir
  if (!r || r.estado !== "na_fila") return { ok: true };
  if (ehProvisorio(r.cliente?.id)) {
    const espera = (await filaCampo(e).listar()).some((i) => i.tipo === "cliente" && (i.corpo as CorpoClienteFila).temp_id === r!.cliente!.id);
    if (espera) return { ok: false, espera: true };
    await guardar({ ...r, erros: ["O cadastro do cliente novo não foi encontrado. Escolha o cliente de novo."] }, "precisa_revisao");
    await anotar(e, { tipo: "revisao", titulo: r.cliente?.nome ?? "Pedido", detalhe: "Precisa de revisão: o cadastro do cliente novo não foi encontrado.", rascunho_id: r.id });
    return { ok: true, recusado: true };
  }
  if (!(await catalogoEmDia(e))) return { ok: false, rede: true };
  const mudou = await precosMudaram(e, r.linhas);
  if (mudou.length) {
    await guardar({ ...r, erros: mudou.map(textoMudanca), mudancas: mudou }, "precisa_revisao");
    await anotar(e, { tipo: "revisao", titulo: r.cliente?.nome ?? "Pedido", detalhe: `Precisa de revisão: ${mudou.length === 1 ? textoMudanca(mudou[0]) : `o preço de ${mudou.length} itens mudou (${textoMudanca(mudou[0])})`}`, rascunho_id: r.id });
    return { ok: true, recusado: true };
  }
  // o dia do orçamento fica fixo desde a primeira tentativa (a repetição tem o mesmo corpo); vencimento no passado vai para hoje (L11)
  if (!r.data_envio) r = await guardar({ ...r, data_envio: hojeISO() }, "na_fila");
  // o código do gerente não está gravado: se o pedido precisava dele e a aba foi fechada desde então, o vendedor digita de novo na revisão
  const codigo = codigosNaMemoria.get(r.id);
  if (corpo.precisa_codigo && !codigo) {
    await guardar({ ...r, erros: ["Este pedido precisa do código do gerente. Abra a revisão e digite o código para enviar."] }, "precisa_revisao");
    await anotar(e, { tipo: "revisao", titulo: r.cliente?.nome ?? "Pedido", detalhe: "Precisa de revisão: falta o código do gerente (ele não fica guardado no aparelho).", rascunho_id: r.id });
    return { ok: true, recusado: true };
  }
  const res = await enviarPedido(r, { vendedorId: corpo.vendedor_id, codigoGerente: codigo });
  if (res.tipo === "rede") return { ok: false, rede: true };
  codigosNaMemoria.delete(r.id);
  await aplicarResultado(r, res);
  if (res.tipo === "revisar") {
    await anotar(e, { tipo: "revisao", titulo: r.cliente?.nome ?? "Pedido", detalhe: `Precisa de revisão: ${res.mensagem}`, rascunho_id: r.id });
    return { ok: true, recusado: true };
  }
  await anotar(e, { tipo: "enviado", titulo: r.cliente?.nome ?? "Pedido", detalhe: `Enviado como orçamento nº ${res.pedido.numero_orcamento ?? ""}`, rascunho_id: r.id });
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
    if (item.tipo === "checkout") return enviarCheckout(item);
    if (item.tipo === "execucao" || item.tipo === "execucao-foto") return enviarExecucao(item); // CRM de campo, fase 3: execução no ponto de venda e fotos (exec-local.ts)
    if (item.tipo === "visita_ditada") return enviarDitadoDaFila(e, item); // CRM-G08: a fala do check-out gravada sem sinal (visita-ditada.ts)
    if (item.tipo === "contagem") return enviarContagem(item); // LX-08: leitura da contagem de estoque (contagem-fila.ts)
    if (item.tipo === "visita") return enviarVisita(item);
    if (item.tipo === "prospeccao") {
      try {
        await api.call(api.client.POST("/campo/prospeccoes", { body: item.corpo as Schemas["ProspeccaoInput"] }));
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
