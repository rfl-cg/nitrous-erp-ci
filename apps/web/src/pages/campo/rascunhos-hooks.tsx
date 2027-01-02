// Os pedidos do vendedor (VC-06): estado, regras e ações. As duas vistas (a de sempre, em `Rascunhos.tsx`, e a do celular, CEL-06b, em
// `celular/RascunhosCelular.tsx`) saem daqui; nada é copiado entre elas. O que a pessoa escolheu ou digitou fica no `EstadoDaTela`,
// para sobreviver à troca de vista quando o aparelho é girado.
import { Warning, ShareNetwork, ClockCountdown, PaperPlaneTilt } from "@phosphor-icons/react";
import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { brl, plural } from "../../lib/format";
import { escolherDocumento } from "../../lib/documentos";
import { escopoDe } from "../../lib/offline/armazem";
import { api, useMe } from "../../lib/session";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { diaISO } from "../../lib/datas";
import { Sheet, useConfirm, useToast } from "../../ui/ui";
import { somaDias } from "../vendas/comum";
import { linkWhatsApp } from "../../lib/whatsapp";
import { assinaturaAlterada, assinaturaValida, AVISO_SEM_FOTO } from "./assinatura";
import { APROVACAO_ENCERRADA, CartaoEnvio } from "./Fecho";
import { useMandarCopia } from "./copia-cliente";
import { assumirRascunho, comPromocoes, subCampo, useCarrinho, type AssinaturaCampo, type RascunhoCampo } from "./carrinho";
import { hojeISO } from "./cliente";
import { msgFixa, msgErro } from "../../lib/erro";
import { enfileirarPedido, tirarDaFila, usarPrecosNovos } from "./fila-campo";
import { paraCorrigir } from "./guardados-regras";
import { useContagemFila } from "./Sincronia";
import { feitos, PASSOS, pagamentoResumo } from "./passos";
import { useRegrasCampo } from "./regras";
import { HISTORICO_DIAS, abaConsumida, abaInicial, assinarDeNovo, fechoInicial, enviarGuardado, precisaAssinarDeNovo, enviarProntos, guardar, remover, reenviarAssinaturas, resumirLista, rotuloEstado, textoDias, totalDe, textoCopiaRascunho, textoTotalMudou, useOnline, useRascunhos, validade, filtrarRascunhos, type FiltroRascunho, type Resultado, type ResumoLote } from "./guardados";
import { parseNum, virgula } from "../../lib/numeros";
import { envioSuspenso, MSG_SUSPENSO } from "../../lib/offline/envio";
import { comUnidade, LinhaProduto } from "../../ui/LinhaProduto";
import "./rascunhos.css";

export type Aba = "rascunhos" | "sistema";

export const nItens = (n: number) => `${n} ${plural(n, "item", "itens")}`;

/**
 * Enviar é um `POST /orcamentos` com o id do rascunho como `Idempotency-Key`; o que o sistema recusar volta como «pontos para conferir».
 */
export function usePedidosDoVendedor({ juntas = false }: { juntas?: boolean } = {}) {
  const c = useCarrinho();
  const { data: me } = useMe();
  const { carregado, rascunhos, enviados } = useRascunhos();
  const online = useOnline();
  const toast = useToast();
  const qc = useQueryClient();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const [aba, setAba] = useEstadoDaTela<Aba>("rasc:aba", abaInicial);
  const [assinado, setAssinado] = useEstadoDaTela("rasc:assinado", () => fechoInicial().assinado); // VU-04
  const [codigo, setCodigo] = useEstadoDaTela("rasc:codigo", () => fechoInicial().codigo); // o do gerente, só enquanto a folha está aberta
  const [cartao, setCartao] = useEstadoDaTela("rasc:cartao", () => fechoInicial().cartao); // VU-12
  const cartaoFocado = useRef("");
  useEffect(() => abaConsumida(), []);
  const [aberto, setAberto] = useEstadoDaTela<string | null>("rasc:aberto", null);
  const [busca, setBusca] = useEstadoDaTela("rasc:busca", "");
  const [filtro, setFiltro] = useEstadoDaTela<FiltroRascunho>("rasc:filtro", "todos");
  const [vendoFiltros, setVendoFiltros] = useEstadoDaTela("rasc:vendoFiltros", false);
  // «Selecionar»: os ids marcados para enviar juntos; `null` = fora do modo de seleção
  const [marcados, setMarcados] = useEstadoDaTela<Set<string> | null>("rasc:marcados", null);
  const funcionarioId = me?.funcionario_id;
  const escopo = me ? escopoDe(me) : undefined;
  const fila = useContagemFila(escopo);
  const opcoes = { vendedorId: funcionarioId };

  const noSistema = useQuery({
    queryKey: ["campo", "enviados", funcionarioId, me?.loja_atual.id],
    enabled: !!funcionarioId && online,
    staleTime: 15_000,
    queryFn: () => api.call(api.client.GET("/orcamentos", { params: { query: { vendedor_id: funcionarioId, de: somaDias(hojeISO(), -30), per_page: 30 } } })),
  });

  const buscandoSistema = !!funcionarioId && noSistema.isPending && online;
  const erroSistema = !!funcionarioId && noSistema.isError;

  const resumo = resumirLista(rascunhos);
  // assinatura que não subiu junto do orçamento (sem rede na hora) tenta de novo quando a lista abre com sinal
  useEffect(() => {
    if (carregado && online) void reenviarAssinaturas();
  }, [carregado, online]);
  const aviso = (res: ResumoLote) => {
    res.avisos.forEach((texto) => toast(texto, "erro"));
    void qc.invalidateQueries({ queryKey: ["campo", "enviados"] });
    if (res.ok) toast(res.ok === 1 ? "1 pedido enviado ao sistema" : `${res.ok} pedidos enviados ao sistema`);
    if (res.revisar) toast(res.revisar === 1 ? "1 pedido precisa de conferência" : `${res.revisar} pedidos precisam de conferência`, "erro");
    if (res.parou) toast("Sem conexão com o sistema. Os pedidos permanecem salvos.", "erro");
  };
  const avisarEnvio = (res: Resultado) => {
    // `largado` (nada foi mandado) e outra loja na sessão trazem o próprio texto: não é falta de sinal
    const largado = res.tipo === "rede" && !!(res.largado || res.outraLoja);
    aviso({ ok: res.tipo === "ok" ? 1 : 0, revisar: res.tipo === "revisar" ? 1 : 0, parou: res.tipo === "rede" && !largado, avisos: res.tipo === "ok" && res.aviso ? [res.aviso] : largado ? [res.mensagem] : [] });
  };
  const enviar = async (r: RascunhoCampo) => {
    const res = await enviarGuardado(r, opcoes);
    // SEG-77: suspenso, o pedido vai para a fila e sobe sozinho
    if (res.tipo === "rede" && res.suspenso) await colocarNaFila([r]);
    else avisarEnvio(res);
    if (res.tipo === "ok") setCartao({ id: r.id, aba, focar: true }); // onde a pessoa está: a aba não muda
    return res;
  };
  // as travas ficam na tela, não na vista: girar o aparelho no meio do envio não libera o botão
  const { executar: enviarVarios, ocupado: enviando } = useAcaoUnicaDaTela("rasc:varios", async (rs: RascunhoCampo[]) => {
    const res = await enviarProntos(rs, opcoes);
    aviso(res);
    if (res.suspensos) await colocarNaFila(res.suspensos);
    if (rs.length === 1 && res.ok === 1) setCartao({ id: rs[0].id, aba, focar: true });
  });
  const visiveis = filtrarRascunhos(rascunhos, busca, filtro);
  // só o pronto entra na seleção; o que já subiu ou deixou de estar pronto sai da conta sozinho
  const selecao = resumo.prontos.filter((r) => marcados?.has(r.id));
  const marcar = (id: string) =>
    setMarcados((m) => {
      const n = new Set(m);
      if (!n.delete(id)) n.add(id);
      return n;
    });
  // sem sinal: o pedido pronto (inclusive o assinado) entra na fila de envio e sobe sozinho quando o sinal voltar (VC-08)
  // ROB-90: devolve `false` quando o aparelho não guardou (o erro já foi mostrado; os pedidos que não entraram seguem como estavam, nunca «Na fila»)
  const colocarNaFila = async (rs: RascunhoCampo[], codigoGerente?: string): Promise<boolean> => {
    if (!escopo) return false;
    try {
      for (const r of [...rs].sort((a, b) => a.mexido_em.localeCompare(b.mexido_em))) await enfileirarPedido(escopo, r, { ...opcoes, codigoGerente });
    } catch (e) {
      toast(msgErro(e, "Não foi possível colocar o pedido na fila."), "erro");
      return false;
    }
    const quando = envioSuspenso() ? "quando o acesso for restabelecido" : "após a reconexão";
    toast(rs.length === 1 ? `Pedido na fila: será enviado ${quando}` : `${rs.length} pedidos na fila: serão enviados ${quando}`);
    if (rs.length === 1) setCartao({ id: rs[0].id, aba: "rascunhos" });
    return true;
  };
  const fecharAssinado = () => {
    setAssinado(undefined);
    setCodigo(undefined);
  };
  /**
   * «Enviar agora» da folha «Pedido assinado»: o mesmo envio dos botões da lista. Sem sinal, ou se o sistema não responder, o pedido
   * vai para a fila (como «Enviar ao sistema» na revisão); recusado, abre o rascunho com os pontos para conferir.
   */
  // dois toques em «Enviar agora»: só o primeiro manda
  const { executar: enviarAssinado, ocupado: enviandoAssinado } = useAcaoUnicaDaTela("rasc:assinado", async (r: RascunhoCampo) => {
    const naFila = async () => {
      if (!(await colocarNaFila([{ ...r, data_envio: r.data_envio ?? hojeISO() }], codigo))) return;
      fecharAssinado();
      setCartao({ id: r.id, aba: "rascunhos", focar: true });
    };
    if (!online) return await naFila();
    const res = await enviarGuardado(r, { ...opcoes, codigoGerente: codigo });
    if (res.tipo === "rede" && !res.largado && !res.outraLoja) return await naFila();
    avisarEnvio(res);
    if (res.tipo === "rede" && res.outraLoja) return; // a folha fica: o pedido segue pronto, na loja dele
    fecharAssinado();
    if (res.tipo === "ok") {
      setCartao({ id: r.id, aba: "sistema", focar: true });
      setAba("sistema");
    } else if (res.tipo === "revisar") setAberto(r.id);
  });
  // abrir um rascunho para mexer: o pedido em andamento, se houver, vai para a lista antes (nada se perde)
  const continuar = async (r: RascunhoCampo, para: "/campo/pedido" | "/campo/revisar") => {
    if (c.rascunho && c.rascunho.id !== r.id && (c.linhas.length || c.cliente)) await guardar(c.rascunho);
    if (r.estado === "na_fila" && escopo) await tirarDaFila(escopo, r.id); // corrigir tira da fila: nada sobe por baixo
    await remover(r);
    assumirRascunho(paraCorrigir(r));
    setAberto(null);
    void nav({ to: para });
  };
  const descartar = async (r: RascunhoCampo) => {
    const saindo = r.estado === "na_fila" ? " Se o envio já começou, ele ainda pode chegar ao sistema: confira em «No sistema»." : "";
    if (!(await confirm("Descartar o rascunho?", `O pedido será excluído deste aparelho.${saindo}`, "Descartar", true))) return;
    if (escopo) await tirarDaFila(escopo, r.id);
    await remover(r);
    setAberto(null);
  };

  const enviarSelecionados = async () => {
    if (online) await enviarVarios(selecao);
    else if (!(await colocarNaFila(selecao))) return;
    setMarcados(null);
  };
  /** O que a folha do rascunho aberto faz, igual nas duas vistas. */
  const daFolha = {
    onFila: async (r: RascunhoCampo) => {
      if (await colocarNaFila([r])) setAberto(null);
    },
    onPrecosNovos: async (r: RascunhoCampo) => {
      if (!escopo) return;
      await usarPrecosNovos(escopo, r);
      toast("Preços atualizados no pedido");
    },
    onFechar: () => setAberto(null),
    onEnviar: async (r: RascunhoCampo) => {
      const res = await enviar(r);
      if (res.tipo === "ok") setAberto(null);
    },
    onContinuar: continuar,
    onDescartar: descartar,
  };

  const sheet = rascunhos.find((r) => r.id === aberto) ?? null;
  // enquanto envia, o rascunho passa por «enviando»: a folha fica até a resposta
  const doAssinado = rascunhos.find((r) => r.id === assinado && (r.estado === "pronto" || enviandoAssinado));
  // o cartão fica na aba onde o pedido estava; o que sobe da fila aparece também em «No sistema»
  const doCartao = cartao && [...rascunhos, ...enviados].find((r) => r.id === cartao.id);
  // no celular as duas listas estão na mesma tela: o cartão não depende de aba
  const mostraCartao = !!doCartao && !doCartao.aviso_envio && (juntas || aba === cartao!.aba || (aba === "sistema" && doCartao.estado === "enviado"));
  // a lista do sistema também sabe se espera aprovação (a resposta do envio pode ter se perdido) e, depois de ter dito que sim, quando o
  // escritório decidiu. Sem nunca ter dito, vale o que o envio respondeu (o aviso de quem ainda não tem pedido de aprovação aberto).
  const noCartao = noSistema.data?.items.find((p) => p.id === doCartao?.pedido_id);
  const [esperou, setEsperou] = useState("");
  if (noCartao && (noCartao.aguardando_aprovacao || noCartao.aprovacao_encerrada) && esperou !== noCartao.id) setEsperou(noCartao.id);
  const aguarda = noCartao && (noCartao.aguardando_aprovacao || esperou === noCartao.id) ? !!noCartao.aguardando_aprovacao : undefined;
  const emAndamento = c.carregado && (c.linhas.length > 0 || !!c.cliente);
  // a chave mantém o mesmo cartão quando a lista termina de carregar em volta dele (sem ela o foco no título se perde)
  const oCartao = mostraCartao ? <CartaoEnvio key="cartao-envio" r={doCartao} aguarda={aguarda} encerrada={noCartao?.aprovacao_encerrada} focar={cartao!.focar ? cartaoFocado : undefined} /> : null;
  return {
    c, me, carregado, rascunhos, enviados, online, toast, node, aba, setAba, assinado, fecharAssinado, cartao, enviandoAssinado, aberto, setAberto, enviando,
    busca, setBusca, filtro, setFiltro, vendoFiltros, setVendoFiltros, marcados, setMarcados, funcionarioId, escopo, fila, noSistema, buscandoSistema, erroSistema, resumo, enviar, enviarVarios,
    visiveis, selecao, marcar, colocarNaFila, enviarAssinado, enviarSelecionados, daFolha, sheet, doAssinado, oCartao, emAndamento,
  };
}

// semCopia: esperando aprovação, ou com ela encerrada sem liberar (aviso), o orçamento não vai ao cliente
export type ItemSistema = { id: string; documento?: "venda"; numero: number; cliente: string; total: number; data: string; situacao: string; semCopia: boolean; aviso?: string; aguardando?: boolean };

/** «No sistema»: a lista do que subiu (a do servidor mais o que este aparelho enviou), o que precisa de nova assinatura e o que conferir. */
export function useNoSistema(itens: Schemas["PedidoResumo"][] | undefined, locais: RascunhoCampo[]) {
  const toast = useToast();
  const mandarCopia = useMandarCopia();
  const qc = useQueryClient();
  // sem funcionário ligado ao usuário (ou sem rede) a lista do sistema não vale: ficam os que subiram deste aparelho
  const doAparelho = (r: RascunhoCampo): ItemSistema => ({ id: r.pedido_id ?? r.id, documento: r.documento, numero: r.numero ?? 0, cliente: r.cliente?.nome ?? "", total: r.total_enviado ?? totalDe(r), data: diaISO(r.enviado_em ?? r.mexido_em, null), situacao: r.aguarda_aprovacao ? "Enviado para aprovação" : "", semCopia: !!r.aguarda_aprovacao, aguardando: !!r.aguarda_aprovacao });
  // CEL-05: a consulta do sistema é a dos orçamentos; as vendas enviadas por este aparelho entram junto
  const vendas = itens ? locais.filter((r) => r.documento === "venda" && !itens.some((p) => p.id === r.pedido_id)).map(doAparelho) : [];
  const doSistema: ItemSistema[] = itens
    ? itens.map((p) => {
        const fim = p.aprovacao_encerrada && APROVACAO_ENCERRADA[p.aprovacao_encerrada];
        return { id: p.id, numero: p.numero_orcamento ?? 0, cliente: p.cliente_nome, total: parseNum(p.total) || 0, data: p.data, situacao: fim ? fim.titulo : p.aguardando_aprovacao ? "Aguardando aprovação" : p.situacao.nome, semCopia: !!fim || !!p.aguardando_aprovacao, aviso: fim?.texto, aguardando: !!p.aguardando_aprovacao };
      })
    // aqui o aparelho não sabe o que o escritório decidiu: diz só que o pedido foi para aprovação
    : locais.map(doAparelho);
  const lista = vendas.length ? [...vendas, ...doSistema].sort((a, b) => b.data.localeCompare(a.data)) : doSistema;
  // o orçamento mudou no sistema depois que o cliente assinou: a assinatura não foi gravada e o cliente precisa ver o documento de agora e assinar de novo
  const [refazer, setRefazer] = useState<{ r: RascunhoCampo; hash: string; total: number; cliente: string; clienteId: string } | null>(null);
  const conflitos = locais.filter(precisaAssinarDeNovo);
  // campo-54: o que ficou diferente do que já tinha subido, até o vendedor dizer que entendeu
  const aConferir = locais.filter((r) => r.aviso_envio);
  const abrirRefazer = async (r: RascunhoCampo) => {
    try {
      const p = await api.call(api.client.GET("/orcamentos/{id}", { params: { path: { id: r.pedido_id! } } }));
      setRefazer({ r, hash: p.assinatura.hash_atual, total: parseNum(p.total) || 0, cliente: p.cliente_nome, clienteId: p.cliente_id });
    } catch (e) {
      toast(msgFixa(e, "Não foi possível abrir o orçamento agora. Confira a conexão."), "erro");
    }
  };
  const gravarDeNovo = async (a: AssinaturaCampo) => {
    if (!refazer) return;
    const res = await assinarDeNovo(refazer.r, a, refazer.hash, refazer.cliente);
    if (res === "ok" || res === "ok_sem_foto") {
      toast(res === "ok" ? "Assinatura registrada no orçamento" : AVISO_SEM_FOTO, res === "ok" ? undefined : "erro");
      setRefazer(null);
      void qc.invalidateQueries({ queryKey: ["campo", "enviados"] });
    } else if (res === "alterado") {
      toast("O orçamento foi alterado novamente. Abra-o e colha a assinatura novamente.", "erro");
      setRefazer(null);
    } else if (envioSuspenso()) {
      toast(MSG_SUSPENSO);
      setRefazer(null);
    } else {
      toast("Sem conexão com o sistema. Tente novamente.", "erro");
    }
  };
  return { lista, conflitos, aConferir, mandarCopia, refazer, setRefazer, abrirRefazer, gravarDeNovo };
}

export function AssinaturasARefazer({ conflitos, onRefazer }: { conflitos: RascunhoCampo[]; onRefazer: (r: RascunhoCampo) => void }) {
  if (!conflitos.length) return null;
  return (
    <ul className="cp-rasc-lista" aria-label="Assinaturas para refazer" data-testid="campo-assinaturas-refazer">
      {conflitos.map((r) => (
        <li key={r.id} className="cp-rasc-it">
          <div className="cp-rasc-corpo estatico">
            <span className="cp-rasc-t"><b>Orçamento nº {r.numero ?? ""}</b><span className="cp-rasc-selo aviso">Assinar novamente</span></span>
            {!r.aviso_envio && <small>{r.cliente?.nome}</small>}
            <small className="aviso">O orçamento foi alterado após a assinatura do cliente; a assinatura não foi registrada. Apresente o orçamento atual e colha uma nova assinatura.</small>
          </div>
          <button type="button" className="btn primary cp-rasc-env" onClick={() => onRefazer(r)} data-testid="campo-assinar-de-novo">Assinar</button>
        </li>
      ))}
    </ul>
  );
}

export function EnviosAConferir({ aConferir }: { aConferir: RascunhoCampo[] }) {
  if (!aConferir.length) return null;
  return (
    <ul className="cp-rasc-lista" aria-label="Pedidos para conferir no sistema" data-testid="campo-envio-aviso">
      {aConferir.map((r) => (
        <li key={r.id} className="cp-rasc-it">
          <div className="cp-rasc-corpo estatico">
            <span className="cp-rasc-t"><b>{r.documento === "venda" ? "Venda" : "Orçamento"} nº {r.numero ?? ""}</b><span className="cp-rasc-selo aviso">Conferir</span></span>
            <small>{r.cliente?.nome}</small>
            <small className="aviso">{r.aviso_envio}</small>
            {r.assinatura?.enviada && r.assinatura.foto && (
              <>
                <small>A foto permanece neste aparelho até o toque em «Entendi», por no máximo {HISTORICO_DIAS} dias.</small>
                <a className="btn cp-rasc-env" href={r.assinatura.foto} download={`fachada-${r.numero ?? "cliente"}.jpg`} data-testid="campo-foto-salvar">Salvar a foto</a>
              </>
            )}
          </div>
          <button type="button" className="btn cp-rasc-env" onClick={() => void guardar({ ...r, aviso_envio: undefined, assinatura: r.assinatura?.enviada ? { ...r.assinatura, foto: undefined } : r.assinatura }, "enviado")}>Entendi</button>
        </li>
      ))}
    </ul>
  );
}

type Pedidos = ReturnType<typeof usePedidosDoVendedor>;

export function PedidoEmAndamento({ p }: { p: Pedidos }) {
  if (!p.emAndamento) return null;
  return (
    <Link to="/campo/pedido" className="cp-card" data-testid="campo-em-andamento">
      <b>Pedido em andamento</b>
      <span>{p.c.cliente ? `${p.c.cliente.nome} · ` : ""}{nItens(p.c.itens)} · {virgula(String(p.c.unidades))} un · <span className="num">{brl(p.c.totalFinal)}</span></span>
    </Link>
  );
}

export function AlertasDosGuardados({ resumo }: { resumo: Pedidos["resumo"] }) {
  return (
    <>
      {resumo.assinadosPendentes > 0 && (
        <p className="cp-rasc-alerta erro" data-testid="campo-aviso-assinados"><Warning className="ic" aria-hidden="true" />{resumo.assinadosPendentes === 1 ? "1 assinado e ainda não enviado" : `${resumo.assinadosPendentes} assinados e ainda não enviados`}</p>
      )}
      {resumo.somem && (
        <p className="cp-rasc-alerta" data-testid="campo-aviso-validade"><Warning className="ic" aria-hidden="true" />{resumo.somem.n === 1 ? "1 expira" : `${resumo.somem.n} expiram`} em até {textoDias(resumo.somem.dias)}</p>
      )}
    </>
  );
}

/** A barra dos marcados ou, fora da seleção, a dos prontos. `botao` é o «Selecionar»/«Cancelar» de quem o traz aqui dentro. */
export function BarraDeEnvio({ p, botao }: { p: Pedidos; botao?: ReactNode }) {
  const { marcados, selecao, resumo, online, enviando } = p;
  if (marcados) {
    return (
      <div className="cp-rasc-lote cp-rasc-sel" data-testid="campo-selecao">
        <span><b>{selecao.length} {selecao.length === 1 ? "selecionado" : "selecionados"}</b> · <span className="num">{brl(selecao.reduce((t, r) => t + totalDe(r), 0))}</span></span>
        {botao}
        <button type="button" className="btn primary" disabled={!selecao.length || enviando} onClick={() => void p.enviarSelecionados()} data-testid="campo-enviar-selecionados">
          {online ? <PaperPlaneTilt className="ic" aria-hidden="true" /> : <ClockCountdown className="ic" aria-hidden="true" />}
          {online ? "Enviar" : "Colocar na fila"} {selecao.length > 0 && selecao.length} {selecao.length === 1 ? "selecionado" : "selecionados"}
        </button>
      </div>
    );
  }
  if (!resumo.prontos.length) return null;
  return (
    <div className="cp-rasc-lote" data-testid="campo-resumo-prontos">
      <span><b>{resumo.prontos.length} {resumo.prontos.length === 1 ? "pronto" : "prontos"}</b> · <span className="num">{brl(resumo.totalProntos)}</span></span>
      {botao}
      <button type="button" className="btn primary" disabled={!online || enviando} onClick={() => void p.enviarVarios(resumo.prontos)} data-testid="campo-enviar-prontos">
        <PaperPlaneTilt className="ic" aria-hidden="true" />Enviar {resumo.prontos.length} {resumo.prontos.length === 1 ? "pronto" : "prontos"}
      </button>
      {!online && (
        <button type="button" className="btn primary" onClick={() => void p.colocarNaFila(resumo.prontos)} data-testid="campo-fila-prontos">
          <ClockCountdown className="ic" aria-hidden="true" />Colocar {resumo.prontos.length} na fila
        </button>
      )}
    </div>
  );
}

/** O rascunho aberto: os passos, os itens, o que o sistema recusou e as ações. */
export function FolhaRascunho({ r, online, onFechar, onEnviar, onContinuar, onDescartar, onPrecosNovos, onFila }: { r: RascunhoCampo | null; online: boolean; onPrecosNovos: (r: RascunhoCampo) => Promise<void>; onFila: (r: RascunhoCampo) => Promise<void>; onFechar: () => void; onEnviar: (r: RascunhoCampo) => Promise<void>; onContinuar: (r: RascunhoCampo, para: "/campo/pedido" | "/campo/revisar") => Promise<void>; onDescartar: (r: RascunhoCampo) => Promise<void> }) {
  const [ocupado, setOcupado] = useState(false);
  const v = r ? validade(r) : null;
  const ok = r ? feitos(r) : [];
  // sem cliente (cadastro novo descartado) não há o que enviar: primeiro «Corrigir o pedido»
  const pronto = !!r && (r.estado === "pronto" || (r.estado === "precisa_revisao" && !!r.cliente));
  const e = r ? rotuloEstado(r) : null;
  const { data: me } = useMe();
  const { promos } = useRegrasCampo();
  // a cópia sai com a promoção de hoje (a do envio), a que o sistema vai aplicar; se ela mudou desde que o rascunho foi guardado, a folha avisa
  const atual = r ? { ...r, linhas: comPromocoes(r.linhas, promos, r.data_envio ?? hojeISO()) } : null;
  const mudou = r && atual && totalDe(atual) !== totalDe(r) ? textoTotalMudou(totalDe(r), totalDe(atual)) : null;
  const mandarCopia = () => {
    if (!atual) return;
    const texto = textoCopiaRascunho(atual, me?.loja_atual.nome ?? "");
    escolherDocumento({ texto, whatsapp: linkWhatsApp(atual.cliente?.telefone, texto) });
  };
  return (
    <Sheet open={!!r} onClose={onFechar} title={r?.cliente?.nome ?? "Rascunho"}>
      {r && e && v && (
        <div className="cp-rasc-fl" data-testid="campo-rascunho-folha">
          <p className="cp-rasc-fl-top">
            <span className={`cp-rasc-selo ${e.tom}`}>{e.texto}</span>
            <b className="num">{brl(totalDe(r))}</b>
          </p>
          <ol className="cp-rasc-passos" aria-label="Etapas do pedido">
            {PASSOS.slice(0, 3).map((p, i) => (
              <li key={p.chave} className={ok[i] ? "feito" : ""}>
                <span>{p.nome}</span>
                <b>{ok[i] ? (p.chave === "cliente" ? r.cliente?.nome : p.chave === "produtos" ? nItens(r.linhas.length) : r.pagamento ? pagamentoResumo(r.pagamento) : "") : "falta"}</b>
              </li>
            ))}
            <li className={assinaturaValida(r) ? "feito" : assinaturaAlterada(r) ? "" : "adiado"}>
              <span>Assinatura</span>
              <b>{assinaturaValida(r) ? (r.assinatura?.lat != null ? "assinado · localização registrada" : "assinado · sem localização") : assinaturaAlterada(r) ? "documento alterado, assinar novamente" : "sem assinatura"}</b>
            </li>
          </ol>
          <ul className="cp-rasc-itens lp-lista" aria-label="Itens do rascunho">
            {r.linhas.map((l) => (
              <LinhaProduto
                key={l.item_id + l.variacao}
                foto={l.foto_id}
                nome={l.variacao ? `${l.nome} ${l.variacao}` : l.nome}
                colunas={[
                  { titulo: "Quantidade", valor: comUnidade(virgula(String(parseNum(l.quantidade) || 0)), l.unidade) },
                  { titulo: "Preço", valor: brl(parseNum(l.valor_unit)) },
                  { titulo: "Total", valor: brl(subCampo(l)) },
                ]}
              />
            ))}
          </ul>
          {r.erros?.length ? (
            <section className="cp-pts" aria-label="Pontos para conferir" data-testid="campo-rascunho-erros">
              <h2><Warning className="ic" />{r.erros.length === 1 ? "1 ponto" : `${r.erros.length} pontos`} para conferir</h2>
              <ul>{r.erros.map((t, i) => <li key={i}>{t}</li>)}</ul>
            </section>
          ) : null}
          {r.aviso && <p className="cp-nota" data-testid="campo-rascunho-aviso">{r.aviso}</p>}
          {mudou && <p className="cp-nota" data-testid="campo-folha-promo-mudou">{mudou}</p>}
          <p className="cp-nota">{r.estado === "na_fila" ? `Na fila: será enviado em ordem ${envioSuspenso() ? "quando o acesso for restabelecido" : "após a reconexão"}.` : v.assinado ? "Assinado: não expira." : `Expira em ${textoDias(v.dias ?? 0)} se não houver alterações.`}</p>
          {!online && <p className="cp-nota" data-testid="campo-folha-offline">Sem conexão: o envio fica para depois da reconexão; ou coloque o pedido na fila, para envio automático.</p>}
          <div className="cp-rasc-ac">
            {r.mudancas?.length ? (
              <button type="button" className="btn primary" disabled={ocupado} onClick={async () => { setOcupado(true); try { await onPrecosNovos(r); } finally { setOcupado(false); } }} data-testid="campo-folha-precos-novos">
                Usar os novos preços
              </button>
            ) : null}
            {pronto && (
              <button
                type="button"
                className="btn primary"
                disabled={!online || ocupado}
                onClick={async () => {
                  setOcupado(true);
                  try {
                    await onEnviar(r);
                  } finally {
                    setOcupado(false);
                  }
                }}
                data-testid="campo-folha-enviar"
              >
                <PaperPlaneTilt className="ic" />{r.estado === "precisa_revisao" ? "Tentar enviar novamente" : "Enviar ao sistema"}
              </button>
            )}
            {!online && r.estado === "pronto" && (
              <button type="button" className="btn primary" disabled={ocupado} onClick={async () => { setOcupado(true); try { await onFila(r); } finally { setOcupado(false); } }} data-testid="campo-folha-fila">
                <ClockCountdown className="ic" />Colocar na fila
              </button>
            )}
            {r.estado !== "enviando" && r.linhas.length > 0 && (
              <button type="button" className="btn" onClick={mandarCopia} data-testid="campo-folha-copia">
                <ShareNetwork className="ic" />Enviar cópia ao cliente
              </button>
            )}
            {r.estado !== "enviando" && (
              <button type="button" className="btn" onClick={() => void onContinuar(r, (pronto && r.estado === "pronto") || r.estado === "na_fila" ? "/campo/revisar" : "/campo/pedido")} data-testid="campo-folha-continuar">
                {r.estado === "precisa_revisao" ? "Corrigir o pedido" : r.estado === "na_fila" ? "Remover da fila e corrigir" : "Continuar o pedido"}
              </button>
            )}
            {r.estado !== "enviando" && (
              <button type="button" className="btn ghost danger" onClick={() => void onDescartar(r)} data-testid="campo-folha-descartar">Descartar</button>
            )}
          </div>
        </div>
      )}
    </Sheet>
  );
}
