import { ehStatus, msgErro, msgErroSimples } from "../../lib/erro";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { OQUE } from "../../lib/nomes-apoio";
import { imprimirDocumento, modoToque } from "../../lib/documentos";
import { abrirWhatsApp, linkWhatsApp } from "../../lib/whatsapp";
import { ApiError, ehProblema } from "@nitrous/api-client";
import { ArrowLeft, ArrowsDownUp, Calculator, CaretDown, ChatCircle, ClockCounterClockwise, Copy, CreditCard, DownloadSimple, Envelope, Flag, Gift, GitDiff, LinkSimple, Package, PaperPlaneTilt, PencilSimple, Percent, Printer, QrCode, Receipt, ShoppingCart, Trash, User, WhatsappLogo } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { abrirNovaAba, avisoPopupBloqueado, brl, dataHoraBR, formatDoc, iniciais, plural } from "../../lib/format";
import { api, useCan, useMe, usePodeImprimir } from "../../lib/session";
import { Mencionar, useMencoes } from "../../ui/Mencionar";
import { CodigoGerenteModal } from "../../ui/CodigoGerenteModal";
import { Anexos } from "../../ui/Anexos";
import { QR } from "../../ui/QR";
import { Empty, Modal, Popover, Spinner, Tabs, useConfirm, useToast } from "../../ui/ui";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { ErroApoio, ErroCarregar, ErroOpcoes, erroDoDetalhe, estadoDaLista } from "../../ui/ErroCarregar";
import { useCopiar } from "../../ui/useCopiar";
import { EnviarWhatsApp } from "./EnviarWhatsApp";
import { resumoEmissao } from "../fiscal/emissao";
import { AgendarRetorno } from "../agenda/AgendarRetorno";
import { AprovacaoCaixa } from "../../ui/AprovacaoCaixa";
import { ContaVenda } from "./ContaVenda";
import { lerSuporte } from "../../lib/suporte";
import { LinkVisto } from "./LinkVisto";
import { LinkPublico } from "../../ui/LinkPublico";
import { LinkPagamentoVenda } from "./LinkPagamentoVenda";
import { dataBRd, ETAPA, SituacaoSelo, useConfigVendas, useMotivosPerda, useSituacoesPedido, type Etapa } from "./comum";
import { useFormatosGerais } from "../../lib/gerais";
import { n2, parseNum, qtd, virgula } from "../../lib/numeros";
import { useImagemProtegida } from "../../lib/imagem";
import { rotuloAcaoPedido } from "../../lib/auditoria-rotulos";

const Revisoes = lazy(() => import("./Revisoes"));

type Aba = "cliente" | "produtos" | "pagamento" | "devolucoes" | "comissao" | "conta" | "revisoes" | "envios" | "historico" | "anotacoes";

// GER-01: o que o gerente liberou, em palavras.
const REGRA_LIBERADA: Record<string, string> = {
  desconto: "desconto",
  preco_travado: "preço travado",
  parcelas: "máximo de parcelas",
  pedido_minimo: "pedido mínimo",
  forma: "forma de pagamento",
  tabela: "tabela de preço",
  abaixo_custo: "venda abaixo do custo",
  alcada: "alçada de aprovação",
  limite_credito: "limite de crédito",
  limite: "limite de valor",
};
const REGRA_EM_REAIS = new Set(["pedido_minimo", "preco_travado", "limite_credito"]);
const textoLiberacao = (regra: string, valorRef: string) => {
  const nome = REGRA_LIBERADA[regra] ?? regra;
  if (!valorRef) return nome;
  if (regra === "desconto") return `desconto de ${virgula(valorRef).replace("%", " %")}`;
  return `${nome}: ${REGRA_EM_REAIS.has(regra) ? `R$ ${n2(valorRef)}` : valorRef}`;
};

/** LX-11: a foto da fachada colhida quando o cliente assinou na tela do vendedor. */
function FotoAssinatura({ origem }: { origem: string }) {
  // o suporte não baixa a foto (a rota é fechada para ele): a tela diz isso em vez de «não foi possível carregar»
  const suporte = !!useMe().data?.suporte;
  const { url, erro } = useImagemProtegida(origem, { ativo: !suporte });
  return (
    <div className="ped-card reveal" data-testid="pedido-foto-assinatura">
      <small className="muted">Foto da fachada (assinatura)</small>
      <div style={{ marginTop: 8 }}>
        {suporte ? <p className="muted">O suporte não vê a foto da fachada.</p> : url ? <img src={url} alt="Fachada do cliente na assinatura" style={{ display: "block", maxWidth: "100%", maxHeight: 320, borderRadius: 8 }} /> : erro ? <p className="muted">Não foi possível carregar a foto.</p> : <Spinner />}
      </div>
    </div>
  );
}

export function PedidoVer({ etapa, id }: { etapa: Etapa; id: string }) {
  const fmt = useFormatosGerais();
  const [copiarComAviso] = useCopiar();
  const E = ETAPA[etapa];
  const can = useCan();
  const podeImp = usePodeImprimir()(etapa === "venda" ? "vendas.vendas" : "vendas.orcamentos");
  // erro-silencioso: só o botão «Cupom de presente»; sem a configuração ele não aparece
  const presente = !!useConfigVendas().data?.cupom_presente && etapa === "venda";
  const podeEnviar = can(`${E.perm}.editar`); // SEG-45: enviar ao cliente exige editar (o service confere o mesmo)
  const qc = useQueryClient();
  const toast = useToast();
  const avisarFalha = useAvisarFalha(); // ROB-86: a API recusar o envio por WhatsApp avisa em vez de sumir (antes de qualquer retorno antecipado)
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const [aba, setAba] = useState<Aba>("cliente");
  const [qr, setQr] = useState(false);
  // CAD-04: cliente bloqueado — o gerente libera só esta venda com o código (o mesmo do desconto)
  const [pedeLiberar, setPedeLiberar] = useState<{ titulo: string; texto: string } | null>(null);
  const [erroCodigo, setErroCodigo] = useState<string | undefined>();
  const [zap, setZap] = useState(false);
  const [linkPag, setLinkPag] = useState(false);
  const [texto, setTexto] = useState("");
  const situacoes = useSituacoesPedido(etapa);
  const motivos = useMotivosPerda();
  const [versaoMotivo, setVersaoMotivo] = useState<string>();
  const [motivoEscolhido, setMotivoEscolhido] = useState("");
  const p = useQuery({ queryKey: ["pedido", id], queryFn: () => api.call(api.client.GET(`${E.api}/{id}` as "/vendas/{id}", { params: { path: { id } } })) });
  const eventos = useQuery({ queryKey: ["pedido-eventos", id], enabled: aba === "historico", queryFn: () => api.call(api.client.GET(`${E.api}/{id}/eventos` as "/vendas/{id}/eventos", { params: { path: { id } } })) });
  const devolucoes = useQuery({ queryKey: ["/devolucoes", "pedido", id], enabled: etapa === "venda" && aba === "devolucoes", queryFn: () => api.call(api.client.GET("/vendas/{id}/devolucoes", { params: { path: { id } } })) });
  const envios = useQuery({ queryKey: ["pedido-envios", id], enabled: aba === "envios", queryFn: () => api.call(api.client.GET(`${E.api}/{id}/envios` as "/vendas/{id}/envios", { params: { path: { id } } })) });
  const anotacoes = useQuery({ queryKey: ["pedido-anotacoes", id], enabled: aba === "anotacoes", queryFn: () => api.call(api.client.GET(`${E.api}/{id}/anotacoes` as "/vendas/{id}/anotacoes", { params: { path: { id } } })) });
  const mencoes = useMencoes("pedido", id, aba === "anotacoes");
  const clienteId = p.data?.cliente_id;
  const cliente = useQuery({ queryKey: ["cliente-do-pedido", clienteId], enabled: !!clienteId && aba === "cliente", queryFn: () => api.call(api.client.GET("/clientes/{id}", { params: { path: { id: clienteId ?? "" } } })), retry: false }); // `enabled` garante o id; o `?? ""` só satisfaz o tipo

  if (p.isLoading) return <Spinner />;
  if (erroDoDetalhe(p)) return <ErroCarregar q={p} oque={`${E.artigo} ${E.nome}`} />;
  if (!p.data) return <Empty title="Documento não encontrado" action={<Link to={E.rota} className="btn">Voltar</Link>} />;
  const d = p.data;
  const numero = (etapa === "venda" ? d.numero_venda : d.numero_orcamento) ?? 0;
  const convertido = etapa === "orcamento" && d.etapa === "venda";
  const sit = convertido && d.situacao_orcamento ? d.situacao_orcamento : d.situacao;
  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["pedido", id] });
    qc.invalidateQueries({ queryKey: ["link-publico"] });
    qc.invalidateQueries({ queryKey: ["pedido-eventos", id] });
    qc.invalidateQueries({ queryKey: ["/orcamentos"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
    qc.invalidateQueries({ queryKey: ["/vendas"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
  };
  const erro = (e: unknown, msg: string) => toast(msgErroSimples(e, msg), "erro");
  const trocar = async (situacao_id: string) => {
    try {
      const n = await api.call(api.client.PUT(`${E.api}/{id}/situacao` as "/vendas/{id}/situacao", { params: { path: { id } }, body: { situacao_id, versao: d.atualizado_em } }));
      toast(`Situação: ${n.situacao.nome}${n.estoque_lancado !== d.estoque_lancado ? (n.estoque_lancado ? " · estoque baixado" : " · estoque estornado") : ""}`);
      if (n.aviso_limite) toast(n.aviso_limite, "erro");
      if (n.aviso_fiscal) toast(n.aviso_fiscal, "erro");
      recarregar();
      // OE-04: orçamento que vai para uma situação de perda ou cancelamento pergunta o motivo (opcional), se a empresa tem a lista
      if (etapa === "orcamento" && /cancel|perd|recus|declin/i.test(n.situacao.nome) && (motivos.data ?? []).length > 0) {
        setMotivoEscolhido(n.motivo_perda_id ?? "");
        setVersaoMotivo(n.atualizado_em);
      }
      if (etapa === "orcamento" && n.situacao.sugere_venda_id && (await confirm("Gerar a venda agora?", `A situação ${n.situacao.nome} sugere gerar a venda deste orçamento.`, "Gerar venda"))) await gerarVenda();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível trocar a situação."), "erro", acaoDoConflito(e, recarregar));
    }
  };
  const gravarMotivo = async () => {
    try {
      await api.call(api.client.PUT("/orcamentos/{id}/motivo-perda", { params: { path: { id } }, body: { motivo_id: motivoEscolhido || undefined, versao: versaoMotivo } }));
      toast("Motivo da perda registrado.");
      setVersaoMotivo(undefined);
      recarregar();
    } catch (e) {
      const acao = acaoDoConflito(e, () => {
        setVersaoMotivo(undefined);
        recarregar();
      });
      toast(msgErroSimples(e, "Não foi possível registrar o motivo."), "erro", acao);
    }
  };
  const gerarVenda = async (codigoGerente?: string) => {
    if (d.importado && !(await confirm("Gerar a venda de um orçamento importado?", "Ele veio de planilha e é só histórico: a venda gerada também não baixa estoque nem lança contas a receber.", "Gerar venda"))) return;
    try {
      const v = await api.call(api.client.POST("/orcamentos/{id}/gerar-venda", { params: { path: { id } }, body: codigoGerente ? { codigo_gerente: codigoGerente } : {} }));
      setPedeLiberar(null);
      setErroCodigo(undefined);
      toast(`Venda nº ${v.numero_venda} gerada${v.estoque_lancado ? " · estoque baixado" : ""}`);
      if (v.aviso_limite) toast(v.aviso_limite, "erro");
      if (v.aviso_fiscal) toast(v.aviso_fiscal, "erro");
      recarregar();
      nav({ to: "/vendas/$id", params: { id } });
    } catch (e) {
      const campos = e instanceof ApiError ? e.fields : {};
      if (campos.cliente_bloqueado) return setPedeLiberar({ titulo: "Cliente bloqueado para vender", texto: campos.cliente_bloqueado }); // CAD-04: o servidor distingue o bloqueio do código errado
      if (codigoGerente && campos.codigo_gerente) return setErroCodigo(campos.codigo_gerente);
      // PERM-09: o orçamento passa dos limites de quem converte: lista o que passa e oferece o código de gerente (ou a aprovação do pedido)
      if (ehProblema(e, "codigo-gerente-exigido")) {
        const texto = Object.entries(campos).map(([c, m]) => (c === "codigo_gerente" ? m : /^itens\.(\d+)\./.test(c) ? `Item ${Number(c.split(".")[1]) + 1}: ${m}` : m)).join(" ");
        return setPedeLiberar({ titulo: "Passa dos seus limites", texto });
      }
      toast(msgErro(e, "Não foi possível gerar a venda."), "erro");
    }
  };
  // "Gerar NFC-e": cria o rascunho da nota do consumidor desta venda e abre a nota (a emissão é na própria nota, em Fiscal › NFC-e).
  const gerarNFCe = async () => {
    try {
      const n = await api.call(api.client.POST("/fiscal/nfce/de-venda", { body: { pedido_id: id } }));
      toast(`Rascunho da NFC-e nº ${n.numero} criado`);
      nav({ to: "/fiscal/nfce/$id/editar", params: { id: n.id } });
    } catch (e) {
      erro(e, "Não foi possível gerar a NFC-e.");
    }
  };
  // "Emitir nota": usa a NF-e desta venda (cria o rascunho se não houver) e envia à SEFAZ; o resultado fica na própria nota.
  const emitirNota = async () => {
    try {
      let notaId: string;
      try {
        notaId = (await api.call(api.client.POST("/fiscal/nfe/de-venda", { body: { pedido_id: id } }))).id;
      } catch (e) {
        if (!ehStatus(e, 409)) throw e;
        const l = await api.call(api.client.GET("/fiscal/nfe", { params: { query: { pedido_id: id, per_page: 20 } } }));
        const existente = l.items.find((x) => x.status === "rascunho" || x.status === "rejeitada") ?? l.items.find((x) => x.status !== "cancelada" && x.status !== "denegada" && x.status !== "inutilizada");
        if (!existente) throw e;
        if (!existente.editavel) {
          toast(`Esta venda já tem a NF-e nº ${existente.numero} (${existente.status}).`);
          nav({ to: "/fiscal/nfe/$id", params: { id: existente.id } });
          return;
        }
        notaId = existente.id;
      }
      if (can("fiscal.notas.emitir")) {
        // se faltar algo (ex.: código IBGE do destinatário), o rascunho fica salvo e o aviso aparece na nota para corrigir
        try {
          const n = await api.call(api.client.POST("/fiscal/nfe/{id}/emitir", { params: { path: { id: notaId } } }));
          const r = resumoEmissao(n, "NF-e");
          toast(r.texto, r.erro ? "erro" : undefined);
        } catch (e) {
          erro(e, "Não foi possível emitir a nota agora.");
        }
      } else toast("Rascunho da NF-e criado. Peça a quem pode emitir para enviá-la à SEFAZ.");
      nav({ to: "/fiscal/nfe/$id", params: { id: notaId } });
    } catch (e) {
      erro(e, "Não foi possível emitir a nota agora.");
    }
  };
  const copiar = async () => {
    try {
      const c = await api.call(api.client.POST(`${E.api}/{id}/copia` as "/vendas/{id}/copia", { params: { path: { id } } }));
      recarregar();
      nav({ to: `${E.rota}/$id/editar`, params: { id: c.id } });
    } catch (e) {
      erro(e, "Não foi possível copiar.");
    }
  };
  const excluir = async () => {
    const msg = etapa === "venda" ? (d.numero_orcamento ? `O estoque baixado volta e o documento volta a ser o orçamento nº ${d.numero_orcamento}.` : "O estoque baixado volta. Não dá para desfazer.") : "Não dá para desfazer.";
    if (!(await confirm(`Excluir ${E.artigo} ${E.nome} nº ${numero}?`, msg, "Excluir", true))) return;
    try {
      await api.call(api.client.POST(`${E.api}/excluir` as "/vendas/excluir", { body: { ids: [id] } }));
      recarregar();
      nav({ to: E.rota });
    } catch (e) {
      erro(e, "Não foi possível excluir.");
    }
  };
  const email = async () => {
    try {
      const r = await api.call(api.client.POST(`${E.api}/enviar` as "/vendas/enviar", { body: { ids: [id] } }));
      if (r.sem_email) toast("O e-mail ainda não está configurado no servidor.", "erro");
      else if (r.falhas.length) toast(r.falhas.join("; "), "erro");
      else toast(`Enviado para ${d.cliente_email}`);
      qc.invalidateQueries({ queryKey: ["pedido-envios", id] });
      qc.invalidateQueries({ queryKey: ["link-publico"] }); // enviar renova a validade do link
      qc.invalidateQueries({ queryKey: ["pedido", id] });
    } catch (e) {
      erro(e, "Não foi possível enviar.");
    }
  };
  const whatsapp = avisarFalha(async () => {
    const r = await api.call(api.client.POST(`${E.api}/enviar` as "/vendas/enviar", { body: { ids: [id], canal: "whatsapp" } }));
    abrirWhatsApp(linkWhatsApp(d.cliente_telefone, r.texto), avisoPopupBloqueado(toast));
    qc.invalidateQueries({ queryKey: ["pedido-envios", id] });
  }, "Não foi possível enviar por WhatsApp.");
  const copiarLink = () => copiarComAviso(d.link, { ok: etapa === "venda" ? "Link de cobrança copiado" : "Link da proposta copiado", falha: "Não consegui copiar o link. Selecione o texto e copie com Ctrl+C." });
  const imprimir = () => modoToque() && d.link ? abrirNovaAba(d.link, { seBloqueada: avisoPopupBloqueado(toast) }) : imprimirDocumento(`/imprimir/${etapa}?ids=${id}`, undefined, avisoPopupBloqueado(toast));
  const anotar = async () => {
    if (!texto.trim()) return;
    try {
      await api.call(api.client.POST(`${E.api}/{id}/anotacoes` as "/vendas/{id}/anotacoes", { params: { path: { id } }, body: { texto, mencoes: mencoes.citados(texto).map((p) => p.id) } }));
      setTexto("");
      qc.invalidateQueries({ queryKey: ["pedido-anotacoes", id] });
    } catch (e) {
      erro(e, "Não foi possível salvar o comentário.");
    }
  };
  const podeEditar = can(`${E.perm}.editar`) && d.situacao.permite_edicao && !convertido;
  const tituloAba: [Aba, string, React.ReactNode][] = [
    ["cliente", "Cliente", <User className="ic sm" key="c" />],
    ["produtos", "Itens", <Package className="ic sm" key="p" />],
    ["pagamento", "Pagamento", <CreditCard className="ic sm" key="g" />],
    ...(etapa === "venda" && can("vendas.devolucoes.ver") ? ([["devolucoes", "Devoluções", <ArrowsDownUp className="ic sm" key="v" />]] as [Aba, string, React.ReactNode][]) : []),
    ...(etapa === "venda" ? ([["comissao", "Comissão", <Percent className="ic sm" key="m" />]] as [Aba, string, React.ReactNode][]) : []),
    ...(etapa === "venda" && can("relatorios.custos.ver") && !lerSuporte() ? ([["conta", "Conta da venda", <Calculator className="ic sm" key="cv" />]] as [Aba, string, React.ReactNode][]) : []),
    ...(etapa === "orcamento" ? ([["revisoes", "Revisões", <GitDiff className="ic sm" key="rv" />]] as [Aba, string, React.ReactNode][]) : []),
    ["envios", "Envios", <PaperPlaneTilt className="ic sm" key="e" />],
    ["historico", "Histórico", <ClockCounterClockwise className="ic sm" key="h" />],
    ["anotacoes", "Anotações", <ChatCircle className="ic sm" key="a" />],
  ];

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={E.rota} className="back">
              <ArrowLeft className="ic sm" /> {E.plural}
            </Link>
          </div>
          <h1 style={{ display: "flex", alignItems: "center", gap: 10 }}>
            {E.Nome} nº {numero} <SituacaoSelo s={sit} />
            {convertido && (
              <Link to="/vendas/$id" params={{ id }} className="conv" style={{ fontSize: 13 }}>
                virou a venda nº {d.numero_venda}
              </Link>
            )}
            {etapa === "venda" && d.numero_orcamento && <span className="pill-t">do orçamento nº {d.numero_orcamento}</span>}
            {d.importado && <span className="pill-t" data-testid="selo-importado" title="Veio de planilha: histórico, sem estoque nem financeiro">importado</span>}
          </h1>
          <div className="sub">
            Criado em {dataHoraBR(d.criado_em)}
            {d.criado_por && ` por ${d.criado_por}`}
          </div>
        </div>
        <div className="actions ver-acoes">
          {d.cliente_id && <AgendarRetorno cliente={{ id: d.cliente_id, nome: d.cliente_fantasia || d.cliente_nome }} origemTipo="pedido" origemId={id} titulo={`Retornar sobre ${etapa === "venda" ? "a venda" : "o orçamento"} nº ${(etapa === "venda" ? d.numero_venda : d.numero_orcamento) ?? ""} · ${d.cliente_fantasia || d.cliente_nome}`} />}
          <Popover
            align="right"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} data-testid="compartilhar">
                <PaperPlaneTilt className="ic" />
                Compartilhar <CaretDown className="ic sm" />
              </button>
            )}
          >
            {(close) => (
              <>
                {podeEnviar && (
                  <>
                    <button className="it" onClick={() => (close(), email())}>
                      <Envelope className="ic" />
                      Por e-mail
                    </button>
                    <button className="it" onClick={() => (close(), whatsapp())}>
                      <WhatsappLogo className="ic" />
                      Por WhatsApp
                    </button>
                    <button className="it" onClick={() => (close(), setZap(true))} data-testid="enviar-pdf-whatsapp">
                      <WhatsappLogo className="ic" />
                      PDF pelo WhatsApp da empresa
                    </button>
                  </>
                )}
                {d.link && (
                  <button className="it" onClick={() => (close(), copiarLink())}>
                    <LinkSimple className="ic" />
                    Copiar link
                  </button>
                )}
                {podeImp && (
                  <button className="it" onClick={() => (close(), imprimir())}>
                    <Printer className="ic" />
                    Imprimir (A4)
                  </button>
                )}
                {etapa === "venda" && podeImp && (
                  <button className="it" onClick={() => (close(), imprimirDocumento(`/imprimir/cupom?id=${id}`, undefined, avisoPopupBloqueado(toast)))}>
                    <Printer className="ic" />
                    Imprimir cupom
                  </button>
                )}
                {presente && podeImp && (
                  <button className="it" onClick={() => (close(), imprimirDocumento(`/imprimir/cupom?id=${id}&presente=1`, undefined, avisoPopupBloqueado(toast)))} data-testid="cupom-presente">
                    <Gift className="ic" />
                    Cupom de presente
                  </button>
                )}
              </>
            )}
          </Popover>
          <Popover
            align="right"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="btn primary" onClick={toggle} aria-expanded={open} data-testid="acoes-pedido">
                <PencilSimple className="ic" />
                Editar <CaretDown className="ic sm" />
              </button>
            )}
          >
            {(close) => (
              <>
                {podeEditar && (
                  <Link to={`${E.rota}/$id/editar`} params={{ id }} className="it" onClick={close}>
                    <PencilSimple className="ic" />
                    Editar {E.nome}
                  </Link>
                )}
                {can(`${E.perm}.editar`) && !convertido && (
                  <div className="it" style={{ display: "block", cursor: "default" }}>
                    <small className="muted" style={{ display: "flex", alignItems: "center", gap: 4, marginBottom: 4 }}>
                      <Flag className="ic sm" /> Alterar situação
                    </small>
                    <select value={d.situacao.id} onChange={(e) => (close(), trocar(e.target.value))} aria-label="Alterar situação" style={{ width: "100%" }}>
                      {(situacoes.data ?? []).map((s) => (
                        <option key={s.id} value={s.id}>
                          {s.nome}
                        </option>
                      ))}
                    </select>
                    {/* os motivos de perda só valem ao cancelar ou perder um orçamento: sem eles a troca grava sem pedir o motivo */}
                    <ErroApoio consultas={etapa === "orcamento" ? [[situacoes, OQUE.situacoes], [motivos, OQUE.motivosPerda]] : [[situacoes, OQUE.situacoes]]} />
                  </div>
                )}
                {can(`${E.perm}.criar`) && (
                  <button className="it" onClick={() => (close(), copiar())}>
                    <Copy className="ic" />
                    Gerar cópia
                  </button>
                )}
                {etapa === "orcamento" && !convertido && can("vendas.vendas.criar") && (
                  <button className="it" onClick={() => (close(), gerarVenda())} data-testid="gerar-venda">
                    <ShoppingCart className="ic" />
                    Gerar venda
                  </button>
                )}
                {etapa === "venda" && can("vendas.devolucoes.criar") && (
                  <button className="it" onClick={() => (close(), nav({ to: "/vendas/devolucoes/nova", search: { venda: d.numero_venda } as never }))} data-testid="gerar-devolucao">
                    <ArrowsDownUp className="ic" />
                    Gerar devolução
                  </button>
                )}
                {etapa === "venda" && (
                  <>
                    {can("fiscal.notas.criar") && (
                      <button className="it" onClick={() => (close(), emitirNota())} data-testid="emitir-nota-venda">
                        <DownloadSimple className="ic" />
                        Emitir nota
                      </button>
                    )}
                    {can("fiscal.notas.criar") && (
                      <button className="it" onClick={() => (close(), gerarNFCe())} data-testid="gerar-nfce-venda">
                        <Receipt className="ic" />
                        Gerar NFC-e
                      </button>
                    )}
                    {can("financeiro.receber.ver") && (
                      <button className="it" onClick={() => (close(), d.situacao.lanca_financeiro ? nav({ to: "/financeiro/contas-a-receber", search: { origem: "venda", origem_id: d.id } as never }) : toast("Esta situação não lança no financeiro. Troque para uma que lance para gerar as contas a receber."))} data-testid="ver-no-financeiro">
                        <CreditCard className="ic" />
                        Ver no financeiro
                      </button>
                    )}
                    {can("financeiro.receber.ver") && can("vendas.vendas.ver") && can("integracoes.mercadopago.cobrar") && (
                      <button className="it" onClick={() => (close(), setLinkPag(true))} data-testid="gerar-link-pagamento-venda">
                        <LinkSimple className="ic" />
                        Gerar link de pagamento
                      </button>
                    )}
                  </>
                )}
                {can(`${E.perm}.excluir`) && d.situacao.permite_edicao && !convertido && (
                  <>
                    <div className="sep" />
                    <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), excluir())}>
                      <Trash className="ic" />
                      Excluir {E.nome}
                    </button>
                  </>
                )}
              </>
            )}
          </Popover>
        </div>
      </div>

      <div className="ped-ver">
        <div>
          <div className="ped-card reveal">
            <div className="top">
              <div>
                <small>{E.Nome}</small>
                <b>nº {numero}</b>
              </div>
              <div>
                <small>Data</small>
                <b>{dataBRd(etapa === "venda" ? d.data_venda : d.data_orcamento)}</b>
              </div>
              <div className="valor num" data-testid="valor-pedido">
                <sup>R$</sup>
                {n2(d.total)}
              </div>
            </div>
            <dl className="kv-l">
              <dt>Situação</dt>
              <dd>
                <SituacaoSelo s={sit} />
              </dd>
              <dt>Cliente</dt>
              <dd>{d.cliente_nome || "Consumidor"}</dd>
              <dt>Vendedor</dt>
              <dd>{d.vendedor_nome || "—"}</dd>
              <dt>Previsão de entrega</dt>
              <dd>{d.prazo_entrega ? dataBRd(d.prazo_entrega) : "—"}</dd>
              {etapa === "orcamento" && d.validade && (
                <>
                  <dt>Validade</dt>
                  <dd>{d.validade}</dd>
                </>
              )}
              {etapa === "orcamento" && d.validade_ate && (
                <>
                  <dt>Válido até</dt>
                  <dd data-testid="validade-ate">
                    {dataBRd(d.validade_ate)}
                    {d.vence_em_dias != null && !convertido && (d.vencido ? <span className="pill-t vencido"> Vencido há {Math.abs(d.vence_em_dias)} {plural(Math.abs(d.vence_em_dias), "dia", "dias")}</span> : <small className="muted"> · vence em {d.vence_em_dias} {plural(d.vence_em_dias, "dia", "dias")}</small>)}
                  </dd>
                </>
              )}
              {(d.liberacoes ?? []).length > 0 && (
                <>
                  <dt>Liberado por</dt>
                  <dd data-testid="ver-liberacoes">
                    {(d.liberacoes ?? []).map((l, i) => (
                      <div key={i}>
                        {l.liberado_por} <small className="muted">({textoLiberacao(l.regra, l.valor_ref)})</small>
                      </div>
                    ))}
                  </dd>
                </>
              )}
              {etapa === "orcamento" && d.motivo_perda && (
                <>
                  <dt>Motivo da perda</dt>
                  <dd data-testid="motivo-perda">{d.motivo_perda}</dd>
                </>
              )}
              <dt>Canal de venda</dt>
              <dd>{d.canal_nome || "—"}</dd>
              <dt>Loja</dt>
              <dd>{d.loja_nome}</dd>
              {etapa === "venda" && (
                <>
                  <dt>Estoque</dt>
                  <dd>{d.estoque_lancado ? "Baixado" : "Não baixado"}</dd>
                </>
              )}
            </dl>
            <small className="muted" style={{ display: "block", marginTop: 12 }}>
              Atualizado em {dataHoraBR(d.atualizado_em)}
            </small>
          </div>
          <div className="ped-card reveal">
            <small className="muted">{etapa === "venda" ? "Link de cobrança" : "Link da proposta"}</small>
            {d.link && (
              <div className="link-card" style={{ marginTop: 6 }}>
                <a href={d.link} target="_blank" rel="noopener" data-testid="link-pedido">
                  {d.link.replace(/^https?:\/\//, "")}
                </a>
                <div className="tools">
                  <button className="icon-btn" onClick={() => setQr(true)} aria-label="QR code">
                    <QrCode className="ic" />
                  </button>
                  <button className="icon-btn" onClick={copiarLink} aria-label="Copiar link">
                    <Copy className="ic" />
                  </button>
                </div>
              </div>
            )}
            <LinkPublico tipo={etapa} id={id} pode={can(`${E.perm}.editar`)} aoMudar={recarregar} />
            <LinkVisto etapa={etapa} id={id} />
          </div>
          <div className="ped-card reveal">
            <Anexos entidade="pedido" id={id} podeEditar={can(`${E.perm}.editar`)} variante="cartao" />
          </div>
        </div>

        <div>
          {/* ALC-02: alçada de venda (também na venda já concretizada: editar para mais, ou reativar, pede aprovação) */}
          <AprovacaoCaixa tipo="venda" alvoId={id} lancada={d.situacao.lanca_estoque || d.situacao.lanca_financeiro} />
          {d.avisos_cadastro.length > 0 && (
            <div className="aviso-cadastro" role="note" data-testid="avisos-cadastro">
              {d.avisos_cadastro.map((a, i) => (
                <p key={i}>
                  <b>{a.nome}</b>: {a.texto}
                </p>
              ))}
            </div>
          )}
          <Tabs items={tituloAba.map(([v, l, ic]) => ({ value: v, label: <span style={{ display: "inline-flex", gap: 6, alignItems: "center" }}>{ic}{l}</span> }))} value={aba} onChange={setAba} />
          <div className="ped-card reveal">
            {aba === "cliente" && (
              <>
                <div style={{ display: "flex", gap: 14, alignItems: "flex-start" }}>
                  <div className="big-avatar">{iniciais(d.cliente_fantasia || d.cliente_nome || "Consumidor")}</div>
                  <dl className="kv-l" style={{ flex: 1 }}>
                    <dt>Razão social</dt>
                    <dd>{d.cliente_nome || "Consumidor (cliente não identificado)"}</dd>
                    <dt>Nome</dt>
                    <dd>{d.cliente_fantasia || "—"}</dd>
                    <dt>CPF/CNPJ</dt>
                    <dd>{d.cliente_documento ? formatDoc(d.cliente_documento) : "—"}</dd>
                    <dt>Telefone</dt>
                    <dd>{d.cliente_telefone || "—"}</dd>
                    <dt>E-mail</dt>
                    <dd>{d.cliente_email || "—"}</dd>
                  </dl>
                </div>
                {d.cliente_id && (
                  <Link to="/cadastros/clientes/$id" params={{ id: d.cliente_id }} className="btn" style={{ marginTop: 12 }}>
                    Visualizar cliente
                  </Link>
                )}
                {(d.endereco_entrega || (cliente.data as { enderecos?: { logradouro?: string; numero?: string; bairro?: string; cidade?: string; uf?: string; cep?: string }[] } | undefined)?.enderecos?.length) && (
                  <div style={{ marginTop: 16 }}>
                    <h3 style={{ fontSize: 13, margin: "0 0 6px" }}>{d.endereco_entrega ? "Endereço de entrega" : "Endereço"}</h3>
                    {(() => {
                      const e = d.endereco_entrega ?? (cliente.data as { enderecos: { logradouro?: string; numero?: string; bairro?: string; cidade?: string; uf?: string; cep?: string }[] }).enderecos[0];
                      return (
                        <p className="muted" style={{ margin: 0 }}>
                          {[e.logradouro, e.numero].filter(Boolean).join(", ")} {e.bairro && `· ${e.bairro}`} · {e.cidade}/{e.uf} {e.cep && `· CEP ${e.cep}`}
                        </p>
                      );
                    })()}
                  </div>
                )}
                {!d.endereco_entrega && <ErroOpcoes q={cliente} oque="o endereço do cliente" />}
              </>
            )}
            {aba === "produtos" && (
              <>
                {d.itens.map((it, i) => (
                  <div className="it-card" key={i}>
                    <div>
                      <b>{it.nome}</b>
                      {it.tabela_nome && <span className="pill-t">{it.tabela_nome}</span>}
                      {it.preco_origem && it.preco_origem !== "manual" && <small className="muted" data-testid="preco-origem"> · {it.preco_origem}</small>}
                      {parseNum(it.desconto_promocao) > 0 && <small className="muted" data-testid="promocao-origem"> · {it.promocao_origem || "Promoção"} (− {brl(it.desconto_promocao)})</small>}
                      {parseNum(it.desconto_cupom) > 0 && <small className="muted" data-testid="cupom-linha"> · Cupom (− {brl(it.desconto_cupom)})</small>}
                      {it.tipo === "servico" && <span className="pill-t">serviço</span>}
                      {it.detalhes && <small className="muted"> · {it.detalhes}</small>}
                      {it.lotes.length > 0 && (
                        <small className="muted" data-testid="lotes-da-linha">
                          {" "}
                          · Lote {it.lotes.map((x) => `${x.codigo} (${qtd(x.quantidade)})`).join(" + ")}
                        </small>
                      )}
                      <div className="meta">
                        <span>{it.codigo}</span>
                        <span>Valor: {fmt.valorUnit(it.valor_unit)}</span>
                        <span>
                          Quantidade: {fmt.qtd(it.quantidade)} {it.unidade}
                        </span>
                        {it.embalagem_id && (
                          <span data-testid="embalagem-da-linha">
                            Embalagem: {qtd(it.embalagem_quantidade)} {it.embalagem_sigla} × {brl(it.embalagem_valor)}
                          </span>
                        )}
                        {parseNum(it.desconto) > 0 && <span>Desconto: {it.desconto_tipo === "percentual" ? `${n2(it.desconto)}%` : brl(it.desconto)}</span>}
                        {d.custo_visivel && (
                          <span>
                            Custo: {fmt.valorUnit(it.custo_unit)} (total {brl(it.custo_total)})
                          </span>
                        )}
                        {d.custo_visivel && it.margem_pct && (
                          <span className={it.abaixo_custo ? "abaixo-custo" : undefined} data-testid="margem-linha">
                            Lucro: {brl(it.lucro)} · Margem {n2(it.margem_pct)}%{it.abaixo_custo && " · abaixo do custo"}
                          </span>
                        )}
                      </div>
                    </div>
                    <b className="num">{brl(it.subtotal)}</b>
                  </div>
                ))}
                <div className="tot-line">
                  <span>
                    Itens · <b>{d.itens.length}</b>
                  </span>
                  {d.custo_visivel && (
                    <span>
                      Custo <b className="num">{brl(d.custo_total)}</b>
                    </span>
                  )}
                  {d.custo_visivel && d.margem_pct && (
                    <span data-testid="margem-total">
                      Lucro <b className="num">{brl(d.lucro)}</b> · Margem <b className="num">{n2(d.margem_pct)}%</b>
                      {d.itens_sem_custo > 0 && <small className="muted"> ({d.itens_sem_custo} sem custo)</small>}
                    </span>
                  )}
                  <span>
                    Total <b className="num">{brl(parseNum(d.total_produtos) + parseNum(d.total_servicos))}</b>
                  </span>
                </div>
              </>
            )}
            {aba === "pagamento" && (
              <>
                <div className="top" style={{ display: "flex", justifyContent: "space-between", paddingBottom: 12, borderBottom: "1px solid var(--border)" }}>
                  <div style={{ display: "flex", gap: 24 }}>
                    <div>
                      <small className="muted">Produtos</small>
                      <div className="num">{brl(d.total_produtos)}</div>
                    </div>
                    <div>
                      <small className="muted">Serviços</small>
                      <div className="num">{brl(d.total_servicos)}</div>
                    </div>
                  </div>
                  <div className="valor num" style={{ fontSize: 24, fontWeight: 600 }}>
                    {brl(d.total)}
                  </div>
                </div>
                <dl className="kv-l" style={{ marginTop: 10 }}>
                  <dt>Frete</dt>
                  <dd>{brl(d.frete)}</dd>
                  <dt>Desconto</dt>
                  <dd>{brl(d.desconto_valor)}</dd>
                  {parseNum(d.desconto_promocoes) > 0 && (
                    <>
                      <dt>Desconto promocional</dt>
                      <dd data-testid="ver-desconto-promocional">{brl(d.desconto_promocoes)}</dd>
                    </>
                  )}
                  {d.cupom_codigo && (
                    <>
                      <dt>Cupom {d.cupom_codigo}</dt>
                      <dd data-testid="ver-cupom">{brl(d.desconto_cupom)}</dd>
                    </>
                  )}
                  <dt>Condição</dt>
                  <dd>{{ sem: "Sem condição de pagamento", avista: "À vista", parcelado: "Parcelado" }[d.condicao]}</dd>
                </dl>
                {d.parcelas.length > 0 && (
                  <>
                    <h3 style={{ fontSize: 14, margin: "18px 0 8px" }}>Parcelas</h3>
                    {d.parcelas.map((pc) => (
                      <div className="it-card" key={pc.numero}>
                        <div>
                          <b>{pc.forma_nome || "Forma não informada"}</b>
                          <span className="pill-t">{d.parcelas.length === 1 ? "Parcela única" : `${pc.numero}/${d.parcelas.length}`}</span>
                          <div className="meta">
                            <span>Vencimento: {dataBRd(pc.vencimento)}</span>
                            {pc.vale_codigo && <span>Vale-compra: {pc.vale_codigo}</span>}
                            {pc.observacao && <span>{pc.observacao}</span>}
                            {pc.plano_conta_nome && <span>Plano de contas: {pc.plano_conta_nome}</span>}
                          </div>
                        </div>
                        <b className="num">{brl(pc.valor)}</b>
                      </div>
                    ))}
                  </>
                )}
              </>
            )}
            {aba === "devolucoes" && (
              <>
                {estadoDaLista(devolucoes, false) === "erro" ? (
                  <ErroCarregar q={devolucoes} oque="as trocas e devoluções" />
                ) : (devolucoes.data ?? []).length === 0 ? (
                  <p className="muted">Nenhuma troca ou devolução desta venda.</p>
                ) : (
                  (devolucoes.data ?? []).map((x) => (
                    <div className="it-card" key={x.id}>
                      <div>
                        <Link to="/vendas/devolucoes" search={{ devolucao: x.id } as never}>
                          <b>{x.tipo === "troca" ? "Troca" : "Devolução"} nº {x.codigo}</b>
                        </Link>
                        <span className="pill-t">{x.destino === "vale" ? `vale ${x.vale_codigo}` : "dinheiro"}</span>
                        <div className="meta">
                          <span>{dataHoraBR(x.devolvido_em)}</span>
                        </div>
                      </div>
                      <b className="num">{brl(x.valor)}</b>
                    </div>
                  ))
                )}
              </>
            )}
            {aba === "comissao" &&
              (parseNum(d.comissao_pct) > 0 ? (
                <dl className="kv-l">
                  <dt>Vendedor</dt>
                  <dd>{d.vendedor_nome}</dd>
                  <dt>Comissão</dt>
                  <dd>{n2(d.comissao_pct)}%</dd>
                  <dt>Base (total da venda)</dt>
                  <dd>{brl(d.total)}</dd>
                  <dt>Valor da comissão</dt>
                  <dd data-testid="comissao">{brl(d.comissao_valor)}</dd>
                </dl>
              ) : (
                <div className="empty" style={{ padding: 24 }}>
                  <b>Sem comissão</b>
                  <br />
                  {d.vendedor_nome ? `${d.vendedor_nome} não tem comissão no cadastro.` : "Esta venda não tem vendedor."}
                </div>
              ))}
            {aba === "conta" && <ContaVenda id={id} />}
            {aba === "revisoes" && <Suspense fallback={<Spinner />}><Revisoes id={id} versao={d.atualizado_em} podeCriar={can("vendas.orcamentos.editar") && !convertido} podeRestaurar={podeEditar} aoMudar={recarregar} /></Suspense>}
            {aba === "envios" &&
              (estadoDaLista(envios, false) === "erro" ? (
                <ErroCarregar q={envios} oque="os envios" />
              ) : (envios.data ?? []).length === 0 ? (
                <div className="empty" style={{ padding: 24 }}>
                  <b>Ainda não há envios.</b>
                  <br />O histórico de mensagens enviadas {etapa === "venda" ? "desta venda" : "deste orçamento"} aparece aqui.
                </div>
              ) : (
                <ul className="timeline-v">
                  {(envios.data ?? []).map((e) => (
                    <li key={e.id}>
                      <b>{{ email: "E-mail", whatsapp: "WhatsApp", sms: "SMS" }[e.canal]}</b> para {e.destino || "—"} {e.status === "falhou" && <span style={{ color: "var(--danger)" }}>· falhou: {e.erro}</span>}
                      {e.status === "retido" && <span style={{ color: "var(--danger)" }} data-testid="envio-retido">· retido, não enviado: {e.erro}</span>}
                      {e.assunto && <small>{e.assunto}</small>}
                      <small>
                        {dataHoraBR(e.criado_em)} · {e.automatico ? "automático (situação)" : e.ator_nome}
                      </small>
                    </li>
                  ))}
                </ul>
              ))}
            {aba === "historico" && (
              <>
                <h3 style={{ fontSize: 14, margin: "0 0 12px" }}>Histórico {etapa === "venda" ? "da venda" : "do orçamento"}</h3>
                {estadoDaLista(eventos, false) === "erro" && <ErroCarregar q={eventos} oque="o histórico" />}
                <ul className="timeline-v">
                  {(eventos.data ?? []).map((e) => {
                    const det = (e.dados ?? {}) as Record<string, unknown>;
                    const sitTxt = det.para ? ` para ${String(det.para)}` : det.situacao && typeof det.situacao === "object" ? ` (situação: ${String((det.situacao as { para: string }).para)})` : "";
                    return (
                      <li key={e.id}>
                        <b title={rotuloAcaoPedido(e.acao).codigo}>
                          O documento {rotuloAcaoPedido(e.acao).texto}
                          {e.acao === "situacao_alterada" && sitTxt}
                          {e.acao === "assinado" && det.nome ? ` (${String(det.nome)})` : ""}
                          {e.acao === "aprovacao_rejeitada" && det.motivo ? `: ${String(det.motivo)}` : ""}
                          {e.acao === "venda_gerada" && ` nº ${String(det.numero_venda)}`}
                          {e.acao === "limite_liberado" && det.liberado_por ? ` (${String(det.liberado_por)})` : ""}
                          {e.acao === "liberacao_gerente" && det.liberado_por ? `: ${String(det.liberado_por)} (${textoLiberacao(String(det.regra), String(det.valor_ref ?? ""))})` : ""}
                        </b>
                        <small>
                          {e.ator_nome || "Sistema"} · {dataHoraBR(e.criado_em)}
                        </small>
                      </li>
                    );
                  })}
                </ul>
              </>
            )}
            {aba === "anotacoes" && (
              <>
                <h3 style={{ fontSize: 14, margin: "0 0 4px" }}>Anotações</h3>
                <small className="muted">Comentários da equipe sobre este registro.</small>
                <div style={{ marginTop: 12 }}>
                  {estadoDaLista(anotacoes, false) === "erro" && <ErroCarregar q={anotacoes} oque="as anotações" />}
                  {(anotacoes.data ?? []).map((a) => (
                    <div className="coment" key={a.id}>
                      <div className="av">{iniciais(a.ator_nome || "?")}</div>
                      <div>
                        <b>{a.ator_nome}</b> <small className="muted">{dataHoraBR(a.criado_em)}</small>
                        <div style={{ whiteSpace: "pre-wrap" }}>{a.texto}</div>
                      </div>
                    </div>
                  ))}
                </div>
                <div style={{ display: "flex", gap: 8, marginTop: 12 }}>
                  <textarea rows={2} value={texto} onChange={(e) => setTexto(e.target.value)} placeholder="Adicionar comentário…" aria-label="Adicionar comentário" style={{ flex: 1 }} onKeyDown={(e) => (e.ctrlKey || e.metaKey) && e.key === "Enter" && anotar()} />
                  <button className="btn primary" onClick={anotar} disabled={!texto.trim()}>
                    Comentar
                  </button>
                </div>
                <Mencionar m={mencoes} texto={texto} mudar={setTexto} />
              </>
            )}
          </div>
          {d.assinatura?.texto && <p role="status">{d.assinatura.texto}</p>}
          {d.assinatura?.tem_foto && <FotoAssinatura origem={`${E.api}/${id}/assinatura-presencial/foto`} />}
          {(d.observacoes || d.observacoes_internas || d.introducao) && (
            <div className="ped-card reveal">
              {d.introducao && etapa === "orcamento" && (
                <>
                  <small className="muted">Introdução da proposta</small>
                  <p style={{ whiteSpace: "pre-wrap", margin: "4px 0 10px" }}>{d.introducao}</p>
                </>
              )}
              {d.observacoes && (
                <>
                  <small className="muted">Observação</small>
                  <p style={{ whiteSpace: "pre-wrap", margin: "4px 0 10px" }}>{d.observacoes}</p>
                </>
              )}
              {d.observacoes_internas && (
                <>
                  <small className="muted">Observação interna</small>
                  <p style={{ whiteSpace: "pre-wrap", margin: "4px 0 0" }} className="muted">
                    {d.observacoes_internas}
                  </p>
                </>
              )}
            </div>
          )}
        </div>
      </div>
      <Modal open={linkPag} onClose={() => setLinkPag(false)} title="Link de pagamento">
        {linkPag && <LinkPagamentoVenda pedidoId={id} />}
      </Modal>
      <Modal open={qr} onClose={() => setQr(false)} title={etapa === "venda" ? "QR code do link de cobrança" : "QR code da proposta"}>
        <div className="qr">
          <QR texto={d.link} />
          <small className="muted">O cliente aponta a câmera e abre {etapa === "venda" ? "a venda" : "a proposta"}.</small>
        </div>
      </Modal>
      <Modal
        open={!!versaoMotivo}
        onClose={() => setVersaoMotivo(undefined)}
        title="Motivo da perda"
        footer={
          <>
            <button className="btn ghost" onClick={() => setVersaoMotivo(undefined)}>
              Agora não
            </button>
            <button className="btn primary" onClick={gravarMotivo} disabled={!motivoEscolhido} data-testid="gravar-motivo">
              Registrar motivo
            </button>
          </>
        }
      >
        <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>Por que este orçamento não virou venda? A resposta alimenta o relatório de orçamentos.</p>
        <select value={motivoEscolhido} onChange={(e) => setMotivoEscolhido(e.target.value)} aria-label="Motivo da perda" style={{ width: "100%" }}>
          <option value="">Escolha o motivo</option>
          {(motivos.data ?? []).map((m) => (
            <option key={m.id} value={m.id}>
              {m.nome}
            </option>
          ))}
        </select>
      </Modal>
      <CodigoGerenteModal
        aberto={pedeLiberar !== null}
        titulo={pedeLiberar?.titulo ?? ""}
        texto={pedeLiberar?.texto ?? null}
        acao="Liberar com o gerente"
        erro={erroCodigo}
        aoFechar={() => (setPedeLiberar(null), setErroCodigo(undefined))}
        aoConfirmar={(c) => gerarVenda(c)}
      />
      {node}
      <EnviarWhatsApp key={String(zap)} aberto={zap} onFechar={() => setZap(false)} etapa={etapa} id={id} clienteNome={d.cliente_nome} numero={numero ? String(numero) : undefined} />
    </>
  );
}
