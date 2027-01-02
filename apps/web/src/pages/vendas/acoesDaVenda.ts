import { ApiError, ehProblema, type Schemas } from "@nitrous/api-client";
import { ArrowsDownUp, Copy, CreditCard, DownloadSimple, Envelope, Gift, LinkSimple, PencilSimple, Printer, Receipt, Rows, ShoppingCart, Signature, Trash, WhatsappLogo, Wrench, type Icon } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { lerTodasAsPaginas, salvarCsv } from "../../lib/csv";
import { fmtDiaISO } from "../../lib/datas";
import { imprimirDocumento, modoToque } from "../../lib/documentos";
import { ehStatus, msgErro, msgErroSimples } from "../../lib/erro";
import { useIntencaoDaTela } from "../../lib/estado-da-tela";
import { abrirNovaAba, avisoPopupBloqueado, contagemSelecionados, plural } from "../../lib/format";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { virgula } from "../../lib/numeros";
import { api, useCan, useMe, usePodeImprimir } from "../../lib/session";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { abrirWhatsApp, linkWhatsApp } from "../../lib/whatsapp";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { useCopiar } from "../../ui/useCopiar";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { useExportarCsv } from "../../ui/useExportarCsv";
import { useConfirm, useToast, type ToastAcao } from "../../ui/ui";
import { resumoEmissao } from "../fiscal/emissao";
import { dataBRd, ETAPA, useConfigVendas, useMotivosPerda, useSituacoesPedido, type Etapa } from "./comum";
import type { consultaDaLista } from "./filtrosDaLista";
import { lerLoteGuardado } from "./loteGuardado";

/**
 * As ações de vendas e orçamentos, num lugar só: a tela do computador e a do celular mostram estas listas, cada uma no seu
 * desenho (CEL-06). Quem pode o quê e o que cada ação pergunta e avisa se decide aqui.
 */
export type Acao = {
  id: string;
  rotulo: string;
  icone: Icon;
  testid?: string;
  perigo?: boolean;
  /** O que o botão do pé diz enquanto grava ou envia; aí `aoTocar` devolve a promessa. */
  ocupado?: string;
  aoTocar: () => void | Promise<unknown>;
};

type Pedido = Schemas["Pedido"];
export type LoteAssinaturas = Schemas["AssinaturaLoteResultado"];
export type LoteDeNotas = { modelo: 55 | 65; ids: string[]; id: string | null };

/**
 * «Emitir nota» de uma venda (tela da venda e ⋮ da lista): usa a NF-e desta venda (cria o rascunho se não houver) e
 * envia à SEFAZ; o resultado fica na própria nota. Quem não pode emitir só fica com o rascunho.
 */
export function useEmitirNotaDaVenda() {
  const can = useCan();
  const toast = useToast();
  const nav = useNavigate();
  const erro = (e: unknown) => toast(msgErroSimples(e, "Não foi possível emitir a nota agora."), "erro");
  return async (pedidoId: string) => {
    try {
      let notaId: string;
      try {
        notaId = (await api.call(api.client.POST("/fiscal/nfe/de-venda", { body: { pedido_id: pedidoId } }))).id;
      } catch (e) {
        if (!ehStatus(e, 409)) throw e;
        const l = await api.call(api.client.GET("/fiscal/nfe", { params: { query: { pedido_id: pedidoId, per_page: 20 } } }));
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
          erro(e);
        }
      } else toast("Rascunho da NF-e criado. Solicite a um usuário com permissão de emissão o envio à SEFAZ.");
      nav({ to: "/fiscal/nfe/$id", params: { id: notaId } });
    } catch (e) {
      erro(e);
    }
  };
}

/** «Ver no financeiro» de uma venda: abre as contas a receber dela; sem lançamento na situação atual, explica. */
export function useVerNoFinanceiroDaVenda() {
  const toast = useToast();
  const nav = useNavigate();
  return (pedidoId: string, lancaFinanceiro: boolean) =>
    lancaFinanceiro
      ? void nav({ to: "/financeiro/contas-a-receber", search: { origem: "venda", origem_id: pedidoId } as never })
      : toast("Esta situação não lança no financeiro. Altere para uma que lance para gerar as contas a receber.");
}

/** Depois de qualquer mudança, as duas listas buscam de novo. */
export function useInvalidarListas() {
  const qc = useQueryClient();
  return () => {
    qc.invalidateQueries({ queryKey: ["/orcamentos"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
    qc.invalidateQueries({ queryKey: ["/vendas"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
  };
}

type Resumo = Schemas["PedidoResumo"];

/**
 * A cópia nasce na loja atual: a de um documento de outra loja pergunta antes (LOJAS-76). Devolve a loja a dizer no aviso,
 * "" quando o documento é da própria loja e null quando a pessoa desiste.
 */
function usePerguntaDaCopia(etapa: Etapa, confirm: ReturnType<typeof useConfirm>["confirm"]) {
  const E = ETAPA[etapa];
  const atual = useMe().data?.loja_atual;
  return async (doc: { loja_id: string; loja_nome: string }, numero: number | string | null | undefined) => {
    if (!atual || doc.loja_id === atual.id) return "";
    const msg = `${E.artigo.toUpperCase()} ${E.nome} nº ${numero} é da loja ${doc.loja_nome}. A cópia é criada na loja ${atual.nome}.`;
    return (await confirm(`Criar a cópia na loja ${atual.nome}?`, msg, "Criar cópia")) ? atual.nome : null;
  };
}

const avisoDaCopia = (loja: string, numero: number | null | undefined) => `Cópia criada${loja ? ` na loja ${loja}` : ""}: nº ${numero}`;

/** As ações de um documento a partir da lista (menu da linha e quadro). `confirm` é o da lista (`useAcoesEmLote`). */
export function useAcoesDaLinha(etapa: Etapa, confirm: ReturnType<typeof useConfirm>["confirm"]) {
  const E = ETAPA[etapa];
  const toast = useToast();
  const nav = useNavigate();
  const invalidar = useInvalidarListas();
  const [copiarComAviso] = useCopiar();
  const avisarFalha = useAvisarFalha(); // ROB-86: a falha da API dessas duas ações do menu ganha aviso

  const gerarVenda = async (id: string, importado = false) => {
    if (importado && !(await confirm("Gerar a venda de um orçamento importado?", "O orçamento foi importado de planilha e é apenas histórico: a venda gerada também não baixa estoque nem lança contas a receber.", "Gerar venda"))) return;
    try {
      const v = await api.call(api.client.POST("/orcamentos/{id}/gerar-venda", { params: { path: { id } }, body: {} }));
      toast(`Venda nº ${v.numero_venda} gerada${v.estoque_lancado ? " · estoque baixado" : ""}`);
      if (v.aviso_fiscal) toast(v.aviso_fiscal, "erro");
      invalidar();
      nav({ to: "/vendas/$id", params: { id: v.id } });
    } catch (e) {
      const bloqueio = e instanceof ApiError ? e.fields.cliente_bloqueado : undefined; // CAD-04: cliente bloqueado
      toast(bloqueio ? `${bloqueio} Abra o orçamento e use «Gerar venda» para liberar com o gerente.` : msgErro(e, "Não foi possível gerar a venda."), "erro");
    }
  };
  const trocar = async (r: Resumo, situacao_id: string, acao?: (p: Pedido) => ToastAcao | undefined): Promise<Pedido | null> => {
    try {
      const p = await api.call(api.client.PUT(`${E.api}/{id}/situacao` as "/vendas/{id}/situacao", { params: { path: { id: r.id } }, body: { situacao_id, versao: r.atualizado_em } }));
      toast(`Situação: ${p.situacao.nome}${p.estoque_lancado ? " · estoque baixado" : ""}`, undefined, acao?.(p));
      if (p.aviso_fiscal) toast(p.aviso_fiscal, "erro");
      invalidar();
      if (etapa === "orcamento" && p.situacao.sugere_venda_id && p.etapa === "orcamento") {
        if (await confirm("Gerar a venda agora?", `A situação ${p.situacao.nome} sugere gerar a venda deste orçamento.`, "Gerar venda")) await gerarVenda(r.id);
      }
      return p;
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível alterar a situação."), "erro", acaoDoConflito(e, invalidar));
      return null;
    }
  };
  const perguntarCopia = usePerguntaDaCopia(etapa, confirm);
  const copiar = async (r: Resumo) => {
    const loja = await perguntarCopia(r, r.numero);
    if (loja === null) return;
    try {
      const p = await api.call(api.client.POST(`${E.api}/{id}/copia` as "/vendas/{id}/copia", { params: { path: { id: r.id } } }));
      toast(avisoDaCopia(loja, etapa === "venda" ? p.numero_venda : p.numero_orcamento));
      if (p.aviso_preco_hoje) toast(p.aviso_preco_hoje);
      invalidar();
      nav({ to: `${E.rota}/$id/editar`, params: { id: p.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível copiar."), "erro");
    }
  };
  const whatsapp = avisarFalha(async (r: Resumo) => {
    const p = await api.call(api.client.GET(`${E.api}/{id}` as "/vendas/{id}", { params: { path: { id: r.id } } }));
    const env = await api.call(api.client.POST(`${E.api}/enviar` as "/vendas/enviar", { body: { ids: [r.id], canal: "whatsapp" } }));
    abrirWhatsApp(linkWhatsApp(p.cliente_telefone, env.texto), avisoPopupBloqueado(toast));
  }, "Não foi possível enviar por WhatsApp.");
  const copiarLink = avisarFalha(async (r: Resumo) => {
    const p = await api.call(api.client.GET(`${E.api}/{id}` as "/vendas/{id}", { params: { path: { id: r.id } } }));
    if (!p.link) return toast("Este link foi cancelado ou expirou. Abra o documento para gerar um novo.", "erro");
    await copiarComAviso(p.link, { ok: etapa === "venda" ? "Link de cobrança copiado" : "Link da proposta copiado", falha: "Não foi possível copiar o link. Selecione o texto e copie com Ctrl+C." });
  }, "Não foi possível copiar o link.");

  return { trocar, gerarVenda, copiar, whatsapp, copiarLink };
}

/** «Exportar planilha»: todas as páginas do que o filtro mostra. */
export function useExportarPedidos(etapa: Etapa, query: ReturnType<typeof consultaDaLista>) {
  const E = ETAPA[etapa];
  const toast = useToast();
  return useExportarCsv(async () => {
    const itens = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET(E.api as "/vendas", { params: { query: { ...query, page, per_page } } })), { avisar: toast });
    const linhas = [["Número", "Cliente", "Fantasia", "Data", "Entrega", "Situação", "Valor", "Vendedor", "Loja"], ...itens.map((x) => [x.numero, x.cliente_nome, x.cliente_fantasia, dataBRd(x.data), fmtDiaISO(x.prazo_entrega), x.situacao.nome, virgula(x.total), x.vendedor_nome, x.loja_nome])];
    salvarCsv(linhas, `${E.plural.toLowerCase()}.csv`);
  }, "Não foi possível exportar a planilha.");
}

const PERM_IMPRIMIR: Record<Etapa, string> = { venda: "vendas.vendas", orcamento: "vendas.orcamentos" };

/** As ações sobre os documentos marcados na lista (e a exclusão e o envio de um só, que o menu da linha usa). */
export function useAcoesEmLote(etapa: Etapa, sel: string[], limpar: () => void) {
  const E = ETAPA[etapa];
  const can = useCan();
  const toast = useToast();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const invalidar = useInvalidarListas();
  const podeImp = usePodeImprimir()(PERM_IMPRIMIR[etapa]);
  const podeEnviar = can(`${E.perm}.editar`); // SEG-45: enviar ao cliente exige editar (o service confere o mesmo)
  const [assinaturas, setAssinaturas] = useState<LoteAssinaturas | null>(null);
  const [lote, setLote] = useState<LoteDeNotas | null>(null);
  const [loteGuardado, setLoteGuardado] = useState<string | null>(lerLoteGuardado);

  // GRAVA-77: a resposta perdida do envio é repetida com a mesma chave e o cliente não recebe o e-mail duas vezes
  const envioEmLote = useIntencaoDaTela(`venda-email-lote:${etapa}`);

  const excluir = async (ids: string[]) => {
    const msg = etapa === "venda" ? "O estoque baixado é devolvido. Venda originada de orçamento volta a ser apenas o orçamento." : "Esta ação não pode ser desfeita.";
    if (!(await confirm(`Excluir ${ids.length === 1 ? `${E.artigo} ${E.nome}` : `${ids.length} ${E.plural.toLowerCase()}`}?`, msg, "Excluir", true))) return;
    try {
      const r = await api.call(api.client.POST(`${E.api}/excluir` as "/vendas/excluir", { body: { ids } }));
      toast(`${r.afetados} ${plural(r.afetados, "excluído", "excluídos")}`);
      limpar();
      invalidar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  /** `aoEnviar` roda só quando algum e-mail saiu: quem marcou pode sair da seleção sem perder o que não foi. */
  const enviar = async (ids: string[], aoEnviar?: () => void) => {
    try {
      const r = await envioEmLote({ ids }, (chave) => api.call(api.client.POST(`${E.api}/enviar` as "/vendas/enviar", { params: { header: cabecalhoIdempotencia(chave) }, body: { ids } })));
      if (!r.sem_email && r.enviados > 0) aoEnviar?.();
      if (r.sem_email) toast("O e-mail ainda não está configurado no servidor.", "erro");
      else toast(`${r.enviados} ${plural(r.enviados, "e-mail enviado", "e-mails enviados")}${r.falhas.length ? ` · ${r.falhas.join("; ")}` : ""}`, r.falhas.length ? "erro" : undefined);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível enviar."), "erro");
    }
  };
  const imprimir = (ids: string[]) => imprimirDocumento(`/imprimir/${etapa}?ids=${ids.join(",")}`, undefined, avisoPopupBloqueado(toast));
  const agrupar = async () => {
    try {
      const p = await api.call(api.client.POST(`${E.api}/agrupar` as "/vendas/agrupar", { body: { ids: sel } }));
      toast(`Agrupados no nº ${etapa === "venda" ? p.numero_venda : p.numero_orcamento}`);
      limpar();
      invalidar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível agrupar."), "erro");
    }
  };
  // ASS-01: o link de assinatura vai aos clientes dos documentos que exigem e ainda esperam o aceite; os demais voltam com o motivo.
  const gerarAssinaturas = async (ids: string[]) => {
    try {
      const r = await api.call(api.client.POST(`${E.api}/enviar-assinatura` as "/vendas/enviar-assinatura", { body: { ids } }));
      if (r.sem_email) toast("O e-mail ainda não está configurado no servidor.", "erro");
      else if (r.ignorados.length || r.falhas.length) setAssinaturas(r);
      else toast(`${r.enviados} link(s) de assinatura enviado(s)`);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível enviar as assinaturas."), "erro");
    }
  };
  const gerarNFSe = async () => {
    if (!can("fiscal.nfse.criar")) return toast("Você não tem permissão para criar notas de serviço.", "erro");
    if (sel.length !== 1) return toast("Selecione uma venda para gerar a NFS-e.", "erro");
    try {
      const n = await api.call(api.client.POST("/fiscal/nfse/de-venda", { body: { pedido_id: sel[0] } }));
      toast(`Rascunho da NFS-e nº ${n.numero} criado`);
      nav({ to: "/fiscal/nfse/$id", params: { id: n.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a NFS-e."), "erro");
    }
  };
  const gerarNFCe = async () => {
    if (!can("fiscal.notas.criar")) return toast("Você não tem permissão para criar notas fiscais.", "erro");
    if (sel.length > 1) return setLote({ modelo: 65, ids: sel, id: null });
    if (sel.length !== 1) return toast("Selecione uma venda para gerar a NFC-e.", "erro");
    try {
      const n = await api.call(api.client.POST("/fiscal/nfce/de-venda", { body: { pedido_id: sel[0] } }));
      toast(`Rascunho da NFC-e nº ${n.numero} criado`);
      nav({ to: "/fiscal/nfce/$id/editar", params: { id: n.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a NFC-e."), "erro");
    }
  };
  const gerarNFe = async () => {
    if (!can("fiscal.notas.criar")) return toast("Você não tem permissão para criar notas fiscais.", "erro");
    if (sel.length > 1) return setLote({ modelo: 55, ids: sel, id: null });
    if (sel.length !== 1) return toast("Selecione uma venda para gerar a NF-e.", "erro");
    try {
      const n = await api.call(api.client.POST("/fiscal/nfe/de-venda", { body: { pedido_id: sel[0] } }));
      toast(`Rascunho da NF-e nº ${n.numero} criado`);
      nav({ to: "/fiscal/nfe/$id/editar", params: { id: n.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a NF-e."), "erro");
    }
  };

  // o toque repetido (duplo clique, botão do pé, item da folha) não envia nem cria duas vezes
  const envio = useAcaoUnica(enviar);
  const agrupamento = useAcaoUnica(agrupar);
  const nfe = useAcaoUnica(gerarNFe);
  const nfce = useAcaoUnica(gerarNFCe);
  const nfse = useAcaoUnica(gerarNFSe);
  const assinatura = useAcaoUnica(gerarAssinaturas);

  const marcados: Acao[] = [];
  if (sel.length > 0) {
    if (podeEnviar) marcados.push({ id: "emails", rotulo: "Enviar e-mails", icone: Envelope, ocupado: "Enviando…", aoTocar: () => envio.executar(sel) });
    if (podeImp) marcados.push({ id: "imprimir", rotulo: "Imprimir", icone: Printer, aoTocar: () => imprimir(sel) });
    if (sel.length > 1 && can(`${E.perm}.criar`)) marcados.push({ id: "agrupar", rotulo: "Agrupar", icone: Rows, ocupado: "Agrupando…", aoTocar: () => agrupamento.executar() });
    if (etapa === "venda")
      marcados.push(
        { id: "nfe", rotulo: "Gerar NF-e", icone: Receipt, ocupado: "Gerando…", aoTocar: () => nfe.executar() },
        { id: "nfce", rotulo: "Gerar NFC-e", icone: Receipt, testid: "gerar-nfce", ocupado: "Gerando…", aoTocar: () => nfce.executar() },
        { id: "nfse", rotulo: "Gerar NFS-e", icone: Wrench, testid: "gerar-nfse", ocupado: "Gerando…", aoTocar: () => nfse.executar() },
      );
    if (podeEnviar) marcados.push({ id: "assinaturas", rotulo: "Gerar e-Assinaturas", icone: Signature, testid: "gerar-assinaturas", ocupado: "Enviando…", aoTocar: () => assinatura.executar(sel) });
  }
  const verLote: Acao | null =
    etapa === "venda" && loteGuardado && can("fiscal.notas.ver") ? { id: "ver-lote", rotulo: "Ver o lote de notas", icone: Receipt, testid: "ver-lote-notas", aoTocar: () => setLote({ modelo: 55, ids: [], id: loteGuardado }) } : null;
  const excluirMarcados: Acao | null =
    sel.length > 0 && can(`${E.perm}.excluir`) ? { id: "excluir", rotulo: `Excluir ${contagemSelecionados(sel.length)}`, icone: Trash, perigo: true, aoTocar: () => void excluir(sel) } : null;

  return {
    node,
    confirm,
    marcados,
    verLote,
    excluirMarcados,
    excluir,
    enviar: envio.executar,
    enviando: envio.ocupado,
    imprimir,
    assinaturas,
    fecharAssinaturas: () => setAssinaturas(null),
    lote,
    fecharLote: () => (setLote(null), limpar(), invalidar()),
    aoCriarLote: (id: string | null) => {
      setLoteGuardado(id);
      setLote((a) => (a ? { ...a, id } : a));
    },
  };
}

/** As ações da tela de um documento (menus «Compartilhar» e «Editar» no computador; folhas no celular). */
export function useAcoesDoPedido(etapa: Etapa, id: string, d: Pedido | undefined) {
  const E = ETAPA[etapa];
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const nav = useNavigate();
  const avisarFalha = useAvisarFalha(); // ROB-86: a API recusar o envio por WhatsApp avisa em vez de sumir
  const [copiarComAviso] = useCopiar();
  const podeImp = usePodeImprimir()(PERM_IMPRIMIR[etapa]);
  // erro-silencioso: só o botão «Cupom de presente»; sem a configuração ele não aparece
  const presente = !!useConfigVendas().data?.cupom_presente && etapa === "venda";
  const podeEnviar = can(`${E.perm}.editar`); // SEG-45: enviar ao cliente exige editar (o service confere o mesmo)
  const emitirNota = useEmitirNotaDaVenda();
  const verNoFinanceiro = useVerNoFinanceiroDaVenda();
  const { confirm, node } = useConfirm();
  const invalidarListas = useInvalidarListas();
  // erro-silencioso: devolvida a Ver.tsx e PaginaDoCelular.tsx, que exibem ErroApoio
  const situacoes = useSituacoesPedido(etapa);
  // erro-silencioso: devolvida a Ver.tsx e PaginaDoCelular.tsx, que exibem ErroApoio
  const motivos = useMotivosPerda();
  // CAD-04: cliente bloqueado — o gerente libera só esta venda com o código (o mesmo do desconto)
  const [pedeLiberar, setPedeLiberar] = useState<{ titulo: string; texto: string } | null>(null);
  const [erroCodigo, setErroCodigo] = useState<string | undefined>();
  const [zap, setZap] = useState(false);
  const [linkPag, setLinkPag] = useState(false);
  const [qr, setQr] = useState(false);
  const [versaoMotivo, setVersaoMotivo] = useState<string>();
  const [motivoEscolhido, setMotivoEscolhido] = useState("");

  const envioDoPedido = useIntencaoDaTela(`venda-email:${etapa}:${id}`); // GRAVA-77
  const convertido = etapa === "orcamento" && d?.etapa === "venda";
  const numero = (etapa === "venda" ? d?.numero_venda : d?.numero_orcamento) ?? 0;
  const podeEditar = can(`${E.perm}.editar`) && !!d?.situacao.permite_edicao && !convertido;

  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["pedido", id] });
    qc.invalidateQueries({ queryKey: ["link-publico"] });
    qc.invalidateQueries({ queryKey: ["pedido-eventos", id] });
    invalidarListas();
  };
  const erro = (e: unknown, msg: string) => toast(msgErroSimples(e, msg), "erro");
  const gerarVenda = async (codigoGerente?: string) => {
    if (!d) return;
    if (d.importado && !(await confirm("Gerar a venda de um orçamento importado?", "O orçamento foi importado de planilha e é apenas histórico: a venda gerada também não baixa estoque nem lança contas a receber.", "Gerar venda"))) return;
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
        return setPedeLiberar({ titulo: "Excede os seus limites", texto });
      }
      toast(msgErro(e, "Não foi possível gerar a venda."), "erro");
    }
  };
  const trocar = async (situacao_id: string) => {
    if (!d) return;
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
      if (etapa === "orcamento" && n.situacao.sugere_venda_id && (await confirm("Gerar a venda agora?", `A situação ${n.situacao.nome} sugere gerar a venda deste orçamento.`, "Gerar venda"))) await vendaUnica.executar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível alterar a situação."), "erro", acaoDoConflito(e, recarregar));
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
  const perguntarCopia = usePerguntaDaCopia(etapa, confirm);
  const copiar = async () => {
    if (!d) return;
    const loja = await perguntarCopia(d, numero);
    if (loja === null) return;
    try {
      const c = await api.call(api.client.POST(`${E.api}/{id}/copia` as "/vendas/{id}/copia", { params: { path: { id } } }));
      if (loja) toast(avisoDaCopia(loja, etapa === "venda" ? c.numero_venda : c.numero_orcamento));
      if (c.aviso_preco_hoje) toast(c.aviso_preco_hoje);
      recarregar();
      nav({ to: `${E.rota}/$id/editar`, params: { id: c.id } });
    } catch (e) {
      erro(e, "Não foi possível copiar.");
    }
  };
  const excluir = async () => {
    if (!d) return;
    const msg = etapa === "venda" ? (d.numero_orcamento ? `O estoque baixado é devolvido e o documento volta a ser o orçamento nº ${d.numero_orcamento}.` : "O estoque baixado é devolvido. Esta ação não pode ser desfeita.") : "Esta ação não pode ser desfeita.";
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
      const r = await envioDoPedido({ ids: [id] }, (chave) => api.call(api.client.POST(`${E.api}/enviar` as "/vendas/enviar", { params: { header: cabecalhoIdempotencia(chave) }, body: { ids: [id] } })));
      if (r.sem_email) toast("O e-mail ainda não está configurado no servidor.", "erro");
      else if (r.falhas.length) toast(r.falhas.join("; "), "erro");
      else toast(r.destino ? `Enviado para ${r.destino}` : "E-mail enviado."); // o endereço é o que o servidor usou, mesmo na repetição
      qc.invalidateQueries({ queryKey: ["pedido-envios", id] });
      qc.invalidateQueries({ queryKey: ["link-publico"] }); // enviar renova a validade do link
      qc.invalidateQueries({ queryKey: ["pedido", id] });
    } catch (e) {
      erro(e, "Não foi possível enviar.");
    }
  };
  const whatsapp = avisarFalha(async () => {
    const r = await api.call(api.client.POST(`${E.api}/enviar` as "/vendas/enviar", { body: { ids: [id], canal: "whatsapp" } }));
    abrirWhatsApp(linkWhatsApp(d?.cliente_telefone ?? "", r.texto), avisoPopupBloqueado(toast));
    qc.invalidateQueries({ queryKey: ["pedido-envios", id] });
  }, "Não foi possível enviar por WhatsApp.");
  const copiarLink = () => copiarComAviso(d?.link ?? "", { ok: etapa === "venda" ? "Link de cobrança copiado" : "Link da proposta copiado", falha: "Não foi possível copiar o link. Selecione o texto e copie com Ctrl+C." });
  const imprimir = () => (modoToque() && d?.link ? abrirNovaAba(d.link, { seBloqueada: avisoPopupBloqueado(toast) }) : imprimirDocumento(`/imprimir/${etapa}?ids=${id}`, undefined, avisoPopupBloqueado(toast)));
  const cupom = (extra: string) => imprimirDocumento(`/imprimir/cupom?id=${id}${extra}`, undefined, avisoPopupBloqueado(toast));

  // o toque repetido (duplo clique, botão do pé, item da folha) não grava, envia nem emite duas vezes
  const vendaUnica = useAcaoUnica(gerarVenda);
  const trocaUnica = useAcaoUnica(trocar);
  const motivoUnico = useAcaoUnica(gravarMotivo);
  const notaUnica = useAcaoUnica(() => emitirNota(id));
  const nfceUnica = useAcaoUnica(gerarNFCe);
  const copiaUnica = useAcaoUnica(copiar);
  const emailUnico = useAcaoUnica(email);
  const zapUnico = useAcaoUnica(whatsapp);

  const compartilhar: Acao[] = [];
  const doDocumento: Acao[] = [];
  if (d) {
    if (podeEnviar)
      compartilhar.push(
        { id: "email", rotulo: "Por e-mail", icone: Envelope, aoTocar: () => emailUnico.executar() },
        { id: "whatsapp", rotulo: "Por WhatsApp", icone: WhatsappLogo, aoTocar: () => zapUnico.executar() },
        { id: "pdf-whatsapp", rotulo: "PDF pelo WhatsApp da empresa", icone: WhatsappLogo, testid: "enviar-pdf-whatsapp", aoTocar: () => setZap(true) },
      );
    if (d.link) compartilhar.push({ id: "link", rotulo: "Copiar link", icone: LinkSimple, aoTocar: () => void copiarLink() });
    if (podeImp) {
      compartilhar.push({ id: "imprimir", rotulo: "Imprimir (A4)", icone: Printer, aoTocar: () => void imprimir() });
      if (etapa === "venda") compartilhar.push({ id: "cupom", rotulo: "Imprimir cupom", icone: Printer, aoTocar: () => cupom("") });
      if (presente) compartilhar.push({ id: "presente", rotulo: "Cupom de presente", icone: Gift, testid: "cupom-presente", aoTocar: () => cupom("&presente=1") });
    }

    // «editar» é um endereço e «situacao» é uma escolha: quem desenha trata os dois; o resto é um toque
    if (podeEditar) doDocumento.push({ id: "editar", rotulo: `Editar ${E.nome}`, icone: PencilSimple, aoTocar: () => void nav({ to: `${E.rota}/$id/editar`, params: { id } }) });
    if (can(`${E.perm}.editar`) && !convertido) doDocumento.push({ id: "situacao", rotulo: "Alterar situação", icone: ArrowsDownUp, aoTocar: () => undefined });
    if (can(`${E.perm}.criar`)) doDocumento.push({ id: "copia", rotulo: "Gerar cópia", icone: Copy, aoTocar: () => copiaUnica.executar() });
    if (etapa === "orcamento" && !convertido && can("vendas.vendas.criar")) doDocumento.push({ id: "gerar-venda", rotulo: "Gerar venda", icone: ShoppingCart, testid: "gerar-venda", ocupado: "Gerando venda…", aoTocar: () => vendaUnica.executar() });
    if (etapa === "venda") {
      if (can("vendas.devolucoes.criar")) doDocumento.push({ id: "devolucao", rotulo: "Gerar devolução", icone: ArrowsDownUp, testid: "gerar-devolucao", aoTocar: () => void nav({ to: "/vendas/devolucoes/nova", search: { venda: d.numero_venda } as never }) });
      if (can("fiscal.notas.criar"))
        doDocumento.push(
          { id: "emitir-nota", rotulo: "Emitir nota", icone: DownloadSimple, testid: "emitir-nota-venda", ocupado: "Emitindo nota…", aoTocar: () => notaUnica.executar() },
          { id: "nfce", rotulo: "Gerar NFC-e", icone: Receipt, testid: "gerar-nfce-venda", aoTocar: () => nfceUnica.executar() },
        );
      if (can("financeiro.receber.ver")) doDocumento.push({ id: "financeiro", rotulo: "Ver no financeiro", icone: CreditCard, testid: "ver-no-financeiro", aoTocar: () => verNoFinanceiro(d.id, d.situacao.lanca_financeiro) });
      if (can("financeiro.receber.ver") && can("vendas.vendas.ver") && can("integracoes.mercadopago.cobrar"))
        doDocumento.push({ id: "link-pagamento", rotulo: "Gerar link de pagamento", icone: LinkSimple, testid: "gerar-link-pagamento-venda", aoTocar: () => setLinkPag(true) });
    }
    if (can(`${E.perm}.excluir`) && d.situacao.permite_edicao && !convertido) doDocumento.push({ id: "excluir", rotulo: `Excluir ${E.nome}`, icone: Trash, perigo: true, aoTocar: () => void excluir() });
  }

  return {
    numero,
    convertido,
    podeEditar,
    compartilhar,
    doDocumento,
    situacoes,
    motivos,
    node,
    recarregar,
    trocar: trocaUnica.executar,
    gerarVenda: vendaUnica.executar,
    copiarLink,
    janelas: {
      pedeLiberar,
      erroCodigo,
      fecharLiberar: () => (setPedeLiberar(null), setErroCodigo(undefined)),
      zap,
      fecharZap: () => setZap(false),
      linkPag,
      fecharLinkPag: () => setLinkPag(false),
      qr,
      abrirQr: () => setQr(true),
      fecharQr: () => setQr(false),
      versaoMotivo,
      fecharMotivo: () => setVersaoMotivo(undefined),
      motivoEscolhido,
      setMotivoEscolhido,
      gravarMotivo: motivoUnico.executar,
    },
  };
}

export type AcoesDoPedido = ReturnType<typeof useAcoesDoPedido>;
