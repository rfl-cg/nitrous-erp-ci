// A página da nota (NF-e e NFC-e): consultas, ações, seções e janelas, iguais no computador e no celular; a lista fica em `./Notas`.
import { useFormatosGerais } from "../../lib/gerais";
import { msgErroSimples } from "../../lib/erro";
import { SeloAssinaturaXML } from "../../ui/SeloAssinaturaXML";
import { abrirWhatsApp, linkWhatsApp } from "../../lib/whatsapp";
import { FinanceiroNota } from "./FinanceiroNota";
import { ArrowLeft, ArrowsClockwise, CheckCircle, Copy, DotsThree, DownloadSimple, Envelope, LinkSimple, PaperPlaneTilt, PencilSimple, Printer, Prohibit, Trash, WhatsappLogo } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, type ReactNode } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { useEstadoDaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { avisoPopupBloqueado, brl, dataHoraBR, formatDoc } from "../../lib/format";
import { api, useCan, usePodeImprimir } from "../../lib/session";
import { ListaEnvios } from "../../ui/ListaEnvios";
import { Empty, Motivo, Popover, Spinner, Tabs, useConfirm, useToast } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { ErroApoio, ErroCarregar, ErroOpcoes, erroDoDetalhe, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { useCopiar } from "../../ui/useCopiar";
import { LinkPublico } from "../../ui/LinkPublico";
import { EmailModal } from "./EmailModal";
import { AgendarRetorno } from "../agenda/AgendarRetorno";
import { TarefasDaConta } from "../agenda/TarefasDaConta";
import { CancelarModal, RegularizarModal, CartaModal, ConciliarModal, imprimirDanfe, useEmissao, VinculoPagamentoModal } from "./emissao";
import { AvisoServidorReserva, OfertaServidorReserva } from "./svc";
import { MODELO, num, Selo, seloNota, useConfigFiscal, JA_EMITIDA, dicaDuplicarDevolucao, type Modelo, type Nota } from "./comum";
import { pesoTela, virgula } from "../../lib/numeros";
import { comUnidade, juntar, LinhaProduto } from "../../ui/LinhaProduto";

export const REPETIR_REJEICAO: Record<string, string> = {
  nao: "Não: a SEFAZ rejeitará novamente. Corrija antes.",
  consultar: "Não emita novamente: consulte antes a situação da nota na SEFAZ.",
  sim: "Sim: a causa é temporária; é possível tentar novamente.",
};


/** Ações do histórico da nota em texto; o motivo da SEFAZ acompanha quando existe. */
export function rotuloEvento(acao: string, nome: string, dados: unknown) {
  const d = (dados ?? {}) as { motivo?: string; sequencia?: number; destino?: string; protocolo?: string; autorizador?: string; justificativa?: string };
  const m = d.motivo ? `: ${d.motivo}` : "";
  const mapa: Record<string, string> = {
    criada: `A ${nome} foi criada e registrada no sistema`,
    importada: "Nota importada de XML",
    atualizada: "Rascunho atualizado",
    duplicada: "Criada por duplicação",
    excluida: "Rascunho excluído",
    enviada_sefaz: "Enviada à SEFAZ",
    contingencia_svc: `Emitida pelo servidor reserva ${d.autorizador ?? "SVC"}${d.justificativa ? `: ${d.justificativa}` : ""}`,
    substituida_por_contingencia: "Substituída por outra nota em contingência: consultar e conciliar",
    contingencia_de_tentativa_normal: "Criada em contingência para substituir a tentativa sem resposta",
    autorizada_apos_substituicao: "Autorizada pela SEFAZ depois de substituída",
    conciliacao_ausencia_confirmada: "A SEFAZ confirmou que não recebeu esta tentativa",
    chave_divergente: "A SEFAZ já tem esta numeração com outra chave: aguardando conciliação",
    conciliada_desistida: "Conciliada: nota abandonada, a outra chave precisa ser cancelada",
    autorizada: `Autorizada pela SEFAZ${d.protocolo ? ` (protocolo ${d.protocolo})` : ""}`,
    rejeitada: `Rejeitada${m}`,
    denegada: `Uso denegado pela SEFAZ${m}`,
    cancelada: "Cancelada",
    cancelamento_confirmado: "Cancelamento confirmado pela consulta à SEFAZ",
    cancelamento_recusado: `Cancelamento recusado pela SEFAZ${m}`,
    carta_correcao: `Carta de correção ${d.sequencia ?? ""} registrada`.replace("  ", " "),
    carta_correcao_recusada: "Carta de correção recusada pela SEFAZ",
    vinculo_pagamento: `Vínculo de pagamento ${d.sequencia ?? ""} registrado`.replace("  ", " "),
    vinculo_pagamento_recusado: `Vínculo de pagamento recusado pela SEFAZ${m}`,
    vinculo_pagamento_cancelado: `Vínculo de pagamento ${d.sequencia ?? ""} cancelado`.replace("  ", " "),
    vinculo_pagamento_cancelado_recusado: `Cancelamento do vínculo de pagamento recusado pela SEFAZ${m}`,
    vinculo_pagamento_conferido: "Vínculo de pagamento conferido com a SEFAZ",
    vinculo_pagamento_liberado: "Vínculo de pagamento não consta na SEFAZ (liberado para novo envio)",
    enviada_por_email: `Enviada por e-mail${d.destino ? ` para ${d.destino}` : ""}`,
  };
  if (mapa[acao]) return mapa[acao];
  if (acao.startsWith("falha_")) return `Falha na comunicação com a SEFAZ (${acao.slice(6)})${m}`;
  return acao;
}

export type Aba = "destinatario" | "produtos" | "transporte" | "detalhes" | "envios" | "historico";
const FRETE_NOME: Record<number, string> = { 0: "Remetente (CIF)", 1: "Destinatário (FOB)", 2: "Terceiros", 3: "Próprio do remetente", 4: "Próprio do destinatário", 9: "Sem ocorrência de transporte" };

/** Endereço em duas linhas, do destinatário e dos locais de retirada e de entrega. */
function Endereco({ e }: { e: { logradouro?: string; numero?: string; complemento?: string; bairro?: string; cidade?: string; uf?: string; cep?: string } }) {
  return (
    <>
      {[e.logradouro, e.numero, e.complemento, e.bairro].filter(Boolean).join(", ") || "—"}
      <br />
      {[e.cidade, e.uf, e.cep].filter(Boolean).join(" · ")}
    </>
  );
}

/** As consultas, as janelas abertas e as permissões da nota, iguais no computador e no celular. */
export function useNotaVer(modelo: Modelo, id: string) {
  const k = `nota:${modelo}:${id}:`;
  const celular = useModoUI() === "celular";
  const fmt = useFormatosGerais();
  const [copiarComAviso] = useCopiar();
  const M = MODELO[modelo];
  const can = useCan();
  const podeImp = usePodeImprimir()("fiscal.notas");
  const podeEnviarEmail = can("fiscal.notas.emitir|fiscal.notas.editar"); // SEG-45: o envio por e-mail exige emitir ou editar notas (o service confere o mesmo)
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const { confirm, node } = useConfirm();
  const [aba, setAba] = useEstadoDaTela<Aba>(`${k}aba`, "produtos");
  // erro-silencioso: o gancho só devolve; `semNota`, chamada pelas duas vistas, mostra o erro
  const nota = useQuery({ queryKey: ["fiscal-nota", modelo, id], queryFn: () => api.call(api.client.GET(`${M.api}/{id}` as "/fiscal/nfe/{id}", { params: { path: { id } } })) });
  // erro-silencioso: o gancho só devolve; `ConteudoDaAba`, usada pelas duas vistas, mostra o erro
  const eventos = useQuery({ queryKey: ["fiscal-nota-eventos", modelo, id], queryFn: () => api.call(api.client.GET(`${M.api}/{id}/eventos` as "/fiscal/nfe/{id}/eventos", { params: { path: { id } } })) });
  // erro-silencioso: o gancho só devolve; `ConteudoDaAba`, usada pelas duas vistas, mostra o erro
  const envios = useQuery({ queryKey: ["fiscal-nota-envios", modelo, id], queryFn: () => api.call(api.client.GET(`${M.api}/{id}/envios` as "/fiscal/nfe/{id}/envios", { params: { path: { id } } })) });
  const emissao = useEmissao(modelo);
  const [emitindo, setEmitindo] = useEstadoDaTela(`${k}emitindo`, false);
  const [cancelando, setCancelando] = useEstadoDaTela(`${k}cancelando`, false);
  const [regularizando, setRegularizando] = useEstadoDaTela(`${k}regularizando`, false);
  const [substituindo, setSubstituindo] = useEstadoDaTela(`${k}substituindo`, false);
  const [corrigindo, setCorrigindo] = useEstadoDaTela(`${k}corrigindo`, false);
  const [vinculando, setVinculando] = useEstadoDaTela(`${k}vinculando`, false);
  const [conciliando, setConciliando] = useEstadoDaTela<{ id: string; numero: number; chave_sefaz: string; denegada: boolean } | null>(`${k}conciliando`, null);
  const [enviando, setEnviando] = useEstadoDaTela(`${k}enviando`, false);
  const n = nota.data;
  // erro-silencioso: o gancho só devolve; `ErroApoio` na vista do computador e na do celular mostra o erro
  const configFiscal = useConfigFiscal(n?.loja_id);
  // X-37: com a chave desligada a entrada só aparece se a nota já tem vínculo enviado (para conferir ou cancelar, sem criar novos).
  // erro-silencioso: o gancho só devolve; `ErroApoio` na vista do computador e na do celular mostra o erro
  const vinculosNota = useQuery({
    queryKey: ["fiscal-nota-vinculos", modelo, id],
    enabled: n?.status === "autorizada" && can("fiscal.notas.emitir"),
    queryFn: () => api.call(api.client.GET(`${M.api}/{id}/vinculos-pagamento` as "/fiscal/nfe/{id}/vinculos-pagamento", { params: { path: { id } } })),
  });
  const vinculoLigado = configFiscal.data?.vincular_pagamento === true;
  const temVinculo = (vinculosNota.data ?? []).length > 0;
  const prazoSubstituicao = n?.prazo_cancelamento_substituicao;
  const dentroPrazoSubstituicao = !!prazoSubstituicao && Date.parse(prazoSubstituicao) > Date.now();
  // erro-silencioso: o gancho só devolve; `ErroOpcoes` na vista do computador e na do celular mostra o erro
  const candidatas = useQuery({
    queryKey: ["fiscal-notas", "substitutas", id, n?.loja_id, "elegibilidade"],
    enabled: modelo === 65 && dentroPrazoSubstituicao && !!n?.pedido_id && !n.contingencia_substituta_id && can("fiscal.notas.cancelar"),
    queryFn: () => api.call(api.client.GET("/fiscal/nfce", {
      params: { query: { loja_id: n!.loja_id, substituta_de: id, per_page: 1 } },
    })),
  });
  const podeSubstituir = dentroPrazoSubstituicao && (n?.contingencia_substituta_id || !!candidatas.data?.items?.length);
  return { modelo, id, fmt, copiarComAviso, M, can, podeImp, podeEnviarEmail, nav, qc, toast, baixar, baixando, confirm, node, aba, setAba, nota, eventos, envios, emissao, emitindo, setEmitindo, cancelando, setCancelando, regularizando, setRegularizando, substituindo, setSubstituindo, corrigindo, setCorrigindo, vinculando, setVinculando, conciliando, setConciliando, enviando, setEnviando, n, configFiscal, vinculosNota, vinculoLigado, temVinculo, dentroPrazoSubstituicao, candidatas, podeSubstituir, celular };
}

/** O que se faz com a nota carregada. */
export function acoesDaNota(v: NotaTela, n: Nota) {
  const { id, M, nav, qc, toast, baixar, confirm, emissao, copiarComAviso, setEmitindo, setConciliando } = v;
  const emitida = n.status === "autorizada" || n.status === "cancelada";
  const abrirConciliar = () => n.divergencia && setConciliando({ id, numero: n.numero, chave_sefaz: n.divergencia.chave_sefaz, denegada: n.divergencia.denegada });
  const emitir = async () => {
    setEmitindo(true);
    await emissao.emitir(id);
    setEmitindo(false);
  };
  const semLink = () => toast("Esta nota não tem link ativo. Gere um novo link antes de enviar.", "erro"); // LINK-01
  const whatsapp = () => (n.link ? abrirWhatsApp(linkWhatsApp(undefined, `${M.nome} nº ${n.numero}: ${n.link}`), avisoPopupBloqueado(toast)) : semLink());
  const copiarLink = () => (n.link ? copiarComAviso(n.link, { ok: "Link do DANFE copiado", falha: "Não foi possível copiar o link." }) : semLink());
  const d = n.destinatario;
  const cadastro = n.destinatario_papel && { cliente: "clientes", fornecedor: "fornecedores", transportadora: "transportadoras" }[n.destinatario_papel];
  const t = n.totais;
  const editar = () => (n.editavel ? nav({ to: `${M.rota}/$id/editar`, params: { id } }) : toast(JA_EMITIDA, "erro"));
  const duplicar = async () => {
    try {
      const c = await api.call(api.client.POST(`${M.api}/{id}/duplicar` as "/fiscal/nfe/{id}/duplicar", { params: { path: { id } } }));
      qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
      toast(`Rascunho nº ${c.numero} criado`);
      nav({ to: `${M.rota}/$id/editar`, params: { id: c.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível duplicar."), "erro");
    }
  };
  const excluir = async () => {
    if (!(await confirm("Excluir o rascunho?", "Esta ação não pode ser desfeita.", "Excluir", true, "Cancelar", v.celular))) return;
    try {
      await api.call(api.client.POST(`${M.api}/excluir` as "/fiscal/nfe/excluir", { body: { ids: [id] } }));
      qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
      toast("Rascunho excluído");
      nav({ to: M.rota });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const baixarXML = () => baixar(`${M.api}/${id}/xml`, { falha: "Não foi possível baixar o XML." });
  const baixarPDF = () => baixar(`${M.api}/${id}/danfe/pdf`, { falha: "Não foi possível baixar o PDF." });
  const impostos = [
    ["Total bruto dos produtos", t.produtos],
    ["Base de cálculo do ICMS", t.base_icms],
    ["Total do ICMS", t.icms],
    ["Base do ICMS ST", t.base_st],
    ["Total do ICMS ST", t.st],
    ["Total de IPI", t.ipi],
    ["Total de PIS", t.pis],
    ["Total de COFINS", t.cofins],
    ["Frete", t.frete],
    ["Seguro", t.seguro],
    ["Desconto", t.desconto],
    ["Outras despesas", t.outras],
  ];
  return { emitida, abrirConciliar, emitir, whatsapp, copiarLink, d, cadastro, t, editar, duplicar, excluir, baixarXML, baixarPDF, impostos };
}

type NotaTela = ReturnType<typeof useNotaVer>;
export type NotaAberta = NotaTela & ReturnType<typeof acoesDaNota> & { n: Nota };

/** Os avisos da nota (rejeição, contingência, alerta, duplicidade, chave divergente, sem resposta). `corrigir` é o botão que o
 *  celular põe na rejeição. */
export function AvisosDaNota({ v, corrigir }: { v: NotaAberta; corrigir?: ReactNode }) {
  const { n, id, can, emissao, emitindo, emitir, abrirConciliar, nav, modelo } = v;
  return (
    <>
      {n.status === "rejeitada" && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} data-testid="aviso-rejeitada">
          <b>Rejeitada: a nota não foi autorizada</b>
          <span className="fis-rejeitada-original" data-testid="rejeitada-original">
            {n.cstat ? <b>{n.cstat} · </b> : null}
            {n.motivo || "A SEFAZ recusou a nota."}
          </span>
          {n.rejeicao && (
            <dl className="fis-rejeicao" data-testid="rejeitada-explicacao">
              <div><dt>Ocorrência</dt><dd>{n.rejeicao.causa}</dd></div>
              <div><dt>Correção</dt><dd>{n.rejeicao.correcao}</dd></div>
              <div>
                <dt>Tentar novamente sem alterações?</dt>
                <dd>{REPETIR_REJEICAO[n.rejeicao.repetir]}</dd>
              </div>
              <small className="muted">Fonte: {n.rejeicao.fonte}</small>
            </dl>
          )}
          {n.rejeicao?.repetir === "consultar" ? (
            <small>Antes de emitir novamente, consulte a situação da nota na SEFAZ: ela pode já estar registrada.</small>
          ) : (
            <small>Corrija o que foi apontado (Editar) e emita novamente. O número é o mesmo.</small>
          )}
          {corrigir}
        </div>
      )}
      {n.forma_emissao === 9 && n.status === "rascunho" && (
        <div className="note warn fis-aviso reveal" role="status"><b>{"EMITIDA EM CONTING\u00caNCIA"}</b><span>{"Transmita em at\u00e9 24 horas. A fila de pendentes fica na lista de NFC-e."}</span></div>
      )}
      <AvisoServidorReserva n={n} />
      {n.status === "autorizada" && n.com_alerta && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} role="status" data-testid="aviso-alerta-sefaz">
          <b>Autorizada com alerta da SEFAZ</b>
          <span>A nota foi autorizada e é válida, mas a SEFAZ registrou {n.alertas_sefaz.length === 1 ? "um aviso" : "avisos"} para conferir:</span>
          {n.alertas_sefaz.length > 0 ? (
            <ul>
              {n.alertas_sefaz.map((a, i) => (
                <li key={i} style={{ overflowWrap: "anywhere" }}>
                  {a}
                </li>
              ))}
            </ul>
          ) : (
            <span style={{ overflowWrap: "anywhere" }}>{n.motivo}</span>
          )}
          <small>Se o aviso for do destinatário, confira o cadastro do cliente com o contador.</small>
        </div>
      )}
      {n.alerta && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} role="alert" data-testid="aviso-duplicidade">
          <b>{modelo === 55 ? "Duas NF-e autorizadas para a mesma operação" : "Duas NFC-e autorizadas para a mesma venda"}</b>
          <span>{n.alerta}</span>
        </div>
      )}
      {n.divergencia && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} role="alert" data-testid="aviso-divergencia">
          <b>A SEFAZ já tem esta numeração com outra chave</b>
          <span style={{ overflowWrap: "anywhere" }}>
            A SEFAZ {n.divergencia.denegada ? "denegou" : "autorizou"} a chave <span className="mono">{n.divergencia.chave_sefaz}</span>, diferente do documento armazenado aqui. A consulta não resolve: é necessário conciliar. Não emita novamente antes disso.
          </span>
          {can("fiscal.notas.emitir") && (
            <div>
              <button className="btn primary" onClick={abrirConciliar} data-testid="conciliar-nota">
                <ArrowsClockwise className="ic" />
                Conciliar
              </button>
            </div>
          )}
        </div>
      )}
      {n.emissao_incerta && n.forma_emissao !== 9 && !n.divergencia && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }} data-testid="aviso-incerta">
          <b>{modelo === 55 && n.contingencia_substituta_id ? "Tentativa normal substituída: conciliação pendente" : "O último envio não teve resposta confirmada"}</b>
          <span>
            {modelo === 55 && n.contingencia_substituta_id
              ? "Consulte quando a SEFAZ voltar a responder: se esta nota tiver sido autorizada, haverá duas e uma precisará ser cancelada."
              : "Consulte a SEFAZ antes de emitir novamente: se a nota já foi recebida, a situação é atualizada aqui."}
          </span>
          {modelo === 55 && n.contingencia_substituta_id && (
            <span>
              <Link to="/fiscal/nfe/$id" params={{ id: n.contingencia_substituta_id }}>Ver a nota que a substituiu</Link>
            </span>
          )}
          <div style={{ display: "flex", flexWrap: "wrap", gap: 8 }}>
            <button className="btn" onClick={() => emissao.consultar(id)}>
              <ArrowsClockwise className="ic" />
              Consultar na SEFAZ
            </button>
            {n.servidor_reserva && can("fiscal.notas.emitir") && (
              <button className="btn" onClick={emitir} disabled={emitindo || n.transmitindo} data-testid="reenviar-servidor-reserva">
                <PaperPlaneTilt className="ic" />
                {emitindo || n.transmitindo ? "Enviando…" : "Reenviar ao servidor reserva"}
              </button>
            )}
          </div>
        </div>
      )}
      <OfertaServidorReserva
        n={n}
        onEmitida={(novo) => {
          emissao.invalidar(id);
          if (novo !== id) nav({ to: "/fiscal/nfe/$id", params: { id: novo } });
        }}
      />
      {n.status === "autorizada" && n.simulado && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }}>
          <b>Nota simulada</b>
          <span>Emitida pelo emissor de demonstração: nada foi enviado à SEFAZ e o documento não tem valor fiscal.</span>
        </div>
      )}
      {n.editavel && n.avisos.length > 0 && (
        <div className="note warn fis-aviso reveal" style={{ marginBottom: 14 }}>
          <b>Antes de emitir</b>
          <ul>
            {n.avisos.map((a, i) => (
              <li key={i}>{a}</li>
            ))}
          </ul>
        </div>
      )}
      {n.editavel && (n.informativos ?? []).length > 0 && (
        <div className="note fis-aviso reveal" role="status" style={{ marginBottom: 14 }}>
          <b>Para saber</b>
          <ul>
            {(n.informativos ?? []).map((a, i) => (
              <li key={i}>{a}</li>
            ))}
          </ul>
        </div>
      )}
    </>
  );
}

export function ConteudoDaAba({ v, aba }: { v: NotaAberta; aba: Aba }) {
  const { n, d, t, cadastro, can, fmt, M, modelo, id, qc, envios, eventos, emitida, impostos } = v;
  return (
    <>
            {aba === "destinatario" &&
              (d ? (
                <>
                  <h3 style={{ margin: "0 0 4px" }}>{d.nome}</h3>
                  {cadastro && d.pessoa_id && can(`cadastros.${cadastro}.ver`) && (
                    <p style={{ margin: "0 0 10px" }}>
                      <Link to={`/cadastros/${cadastro}/${d.pessoa_id}` as "/cadastros/clientes/$id"} className="btn" data-testid="ver-cadastro">
                        Ver cadastro
                      </Link>
                    </p>
                  )}
                  <dl className="kv-l">
                    <dt>CPF/CNPJ</dt>
                    <dd>{formatDoc(d.documento) || "—"}</dd>
                    <dt>Contribuinte</dt>
                    <dd>{d.indicador_ie === 1 ? "Contribuinte ICMS" : d.indicador_ie === 2 ? "Contribuinte isento" : "Não contribuinte"}</dd>
                    <dt>Inscrição estadual</dt>
                    <dd>{d.ie || "—"}</dd>
                    <dt>Telefone</dt>
                    <dd>{d.telefone || "—"}</dd>
                    <dt>E-mail</dt>
                    <dd>{d.email || "—"}</dd>
                    <dt>Endereço</dt>
                    <dd>
                      <Endereco e={d} />
                    </dd>
                  </dl>
                </>
              ) : (
                <p className="muted">Consumidor não identificado.</p>
              ))}
            {aba === "destinatario" &&
              ([["Local de retirada", n.retirada], ["Local de entrega", n.entrega]] as const).map(([titulo, l]) => l && (
                <section key={titulo} aria-label={titulo} style={{ marginTop: 14 }}>
                  <h4 style={{ margin: "0 0 4px" }}>{titulo}</h4>
                  <dl className="kv-l">
                    <dt>Nome</dt>
                    <dd>{l.nome || "—"}</dd>
                    <dt>CPF/CNPJ</dt>
                    <dd>{formatDoc(l.documento) || "—"}</dd>
                    <dt>Inscrição estadual</dt>
                    <dd>{l.ie || "—"}</dd>
                    <dt>Telefone</dt>
                    <dd>{l.telefone || "—"}</dd>
                    <dt>E-mail</dt>
                    <dd>{l.email || "—"}</dd>
                    <dt>Endereço</dt>
                    <dd>
                      <Endereco e={l} />
                    </dd>
                  </dl>
                </section>
              ))}
            {aba === "produtos" && (
              <ul className="lp-lista" aria-label="Itens da nota">
                {n.itens.map((it) => (
                  <LinhaProduto
                    key={it.ordem}
                    foto={it.foto_id}
                    nome={it.descricao}
                    secundaria={juntar(`Cód. ${it.codigo || "—"}`, `CFOP ${it.cfop}`, `NCM ${it.ncm || "—"}`, it.grupo_nome || "Sem grupo de tributação", `ICMS ${it.impostos.icms.situacao}`, num(it.impostos.icms.valor) > 0 && brl(it.impostos.icms.valor))}
                    colunas={[
                      { titulo: "Quantidade", valor: comUnidade(fmt.qtd(it.quantidade), it.unidade) },
                      { titulo: "Preço", valor: fmt.valorUnit(it.valor_unit) },
                      { titulo: "Total", valor: brl(it.subtotal) },
                    ]}
                  />
                ))}
              </ul>
            )}
            {aba === "transporte" && (
              <dl className="kv-l">
                <dt>Frete</dt>
                <dd>{FRETE_NOME[n.transporte.modalidade]}</dd>
                {n.transporte.nome && (
                  <>
                    <dt>Transportadora</dt>
                    <dd>{n.transporte.nome}</dd>
                  </>
                )}
                <dt>Volumes</dt>
                <dd>{n.transporte.volume.quantidade || "—"}</dd>
                <dt>Espécie</dt>
                <dd>{n.transporte.volume.especie || "—"}</dd>
                <dt>Peso líquido</dt>
                <dd>{pesoTela(n.transporte.volume.peso_liquido) || "—"}</dd>
                <dt>Peso bruto</dt>
                <dd>{pesoTela(n.transporte.volume.peso_bruto) || "—"}</dd>
              </dl>
            )}
            {aba === "detalhes" && (
              <>
                <dl className="kv-l">
                  <dt>Modelo e série</dt>
                  <dd>
                    {n.modelo} · {n.serie}
                  </dd>
                  <dt>Natureza da operação</dt>
                  <dd>{n.natureza_nome || "—"}</dd>
                  <dt>Finalidade</dt>
                  <dd>{["", "NF-e normal", "Complementar", "Ajuste", "Devolução"][n.finalidade]}</dd>
                  <dt>Consumidor final</dt>
                  <dd>{n.consumidor_final ? "Sim" : "Não"}</dd>
                  <dt>Chave de acesso</dt>
                  <dd className="mono" style={{ wordBreak: "break-all" }}>{n.chave || "Ainda não emitida"}</dd>
                  <dt>Protocolo de autorização</dt>
                  <dd className="mono">{n.protocolo || "—"}</dd>
                  {n.verificacao_xml && <>
                    <dt>Assinatura do XML</dt>
                    <dd><SeloAssinaturaXML verificacao={n.verificacao_xml} motivo /></dd>
                  </>}
                  <dt>Retorno da SEFAZ</dt>
                  <dd>{n.cstat ? `${n.cstat} — ${n.motivo}` : "—"}</dd>
                  {n.status === "autorizada" && n.prazo_cancelamento && (
                    <>
                      <dt>Cancelamento até</dt>
                      <dd>{dataHoraBR(n.prazo_cancelamento)}</dd>
                    </>
                  )}
                  {n.status === "autorizada" && !n.cancelavel && n.prazo_regularizacao && (
                    <>
                      <dt>Regularizar estoque até</dt>
                      <dd data-testid="prazo-regularizacao">{dataHoraBR(n.prazo_regularizacao).slice(0, 10)}</dd>
                    </>
                  )}
                  {n.link && emitida && (
                    <>
                      <dt>Link público do DANFE</dt>
                      <dd className="mono" style={{ wordBreak: "break-all" }} data-testid="link-danfe">
                        {n.link}
                      </dd>
                    </>
                  )}
                </dl>
                {(emitida || n.status === "denegada") && (
                  <LinkPublico tipo={modelo === 55 ? "nfe" : "nfce"} id={id} pode={can("fiscal.notas.emitir|fiscal.notas.editar")} aoMudar={() => void qc.invalidateQueries({ queryKey: ["fiscal-nota", modelo, id] })} />
                )}
                <h4 style={{ margin: "16px 0 6px" }}>Totais de impostos</h4>
                <dl className="kv-l fis-imp">
                  {impostos.map(([k, v]) => (
                    <div key={k} style={{ display: "contents" }}>
                      <dt>{k}</dt>
                      <dd>{brl(v)}</dd>
                    </div>
                  ))}
                  <dt>Tributos aproximados</dt>
                  <dd>{brl(t.tributos)}</dd>
                  <dt>
                    <b>Total da {M.nome}</b>
                  </dt>
                  <dd>
                    <b>{brl(t.total)}</b>
                  </dd>
                </dl>
                {n.info_complementar && (
                  <>
                    <h4 style={{ margin: "16px 0 6px" }}>Informações complementares</h4>
                    <p style={{ whiteSpace: "pre-wrap", margin: 0, color: "var(--text-2)" }}>{n.info_complementar}</p>
                  </>
                )}
              </>
            )}
            {aba === "envios" && (estadoDaLista(envios, false) === "erro" ? (
              <ErroCarregar q={envios} oque="os envios" />
            ) : (
              <ListaEnvios
                vazioTitulo="Ainda não há envios"
                vazioTexto={`O histórico de mensagens enviadas desta ${M.nome} aparece aqui.`}
                itens={(envios.data ?? []).map((e) => ({
                  id: e.id,
                  texto: `${e.status === "enviado" ? "E-mail enviado" : "Falha no envio"} para ${e.destino}${e.anexos.length > 0 ? ` com ${e.anexos.join(" e ")}` : ""}${e.erro ? `: ${e.erro}` : ""}`,
                  meta: e.ator_nome,
                  criado_em: e.criado_em,
                }))}
              />
            ))}
            {aba === "historico" && estadoDaLista(eventos, false) === "erro" && <ErroCarregar q={eventos} oque="o histórico" />}
            {aba === "historico" && (
              <ul className="timeline-v">
                {(eventos.data ?? []).map((e) => (
                  <li key={e.id}>
                    {rotuloEvento(e.acao, M.nome, e.dados)}
                    <small>
                      {dataHoraBR(e.criado_em)} · {e.ator_nome}
                    </small>
                  </li>
                ))}
              </ul>
            )}
    </>
  );
}

export function JanelasDaNota({ v }: { v: NotaAberta }) {
  const { n, d, id, modelo, nav, node, emissao, cancelando, substituindo, setCancelando, setSubstituindo, regularizando, setRegularizando, corrigindo, setCorrigindo, vinculando, setVinculando, vinculoLigado, conciliando, setConciliando, enviando, setEnviando } = v;
  return (
    <>
      <CancelarModal
        modelo={modelo}
        nota={cancelando || substituindo ? {
          id, numero: n.numero, ambiente: n.ambiente, prazo_cancelamento: n.prazo_cancelamento,
          substituicao: substituindo && n.prazo_cancelamento_substituicao ? {
            prazo: n.prazo_cancelamento_substituicao, lojaId: n.loja_id, vinculada: n.contingencia_substituta_id,
          } : undefined,
        } : null}
        onClose={() => { setCancelando(false); setSubstituindo(false); }}
        onFeito={() => emissao.invalidar(id)}
      />
      <RegularizarModal modelo={modelo} nota={regularizando ? { id, numero: n.numero, prazo_regularizacao: n.prazo_regularizacao } : null} onClose={() => setRegularizando(false)} onGerada={(novo) => nav({ to: "/fiscal/nfe/$id/editar", params: { id: novo } })} />
      {emissao.painel}
      <CartaModal nota={corrigindo ? { id, numero: n.numero, ambiente: n.ambiente } : null} onClose={() => setCorrigindo(false)} onFeito={() => emissao.invalidar(id)} />
      <VinculoPagamentoModal permitirNovo={vinculoLigado} modelo={modelo} nota={vinculando ? { id, numero: n.numero, ambiente: n.ambiente } : null} onClose={() => setVinculando(false)} onFeito={() => emissao.invalidar(id)} />
      <ConciliarModal modelo={modelo} nota={conciliando} onClose={() => setConciliando(null)} onFeito={() => emissao.invalidar(id)} />
      <EmailModal modelo={modelo} nota={enviando ? { id, numero: n.numero } : null} padrao={d?.email} onClose={() => setEnviando(false)} onFeito={() => emissao.invalidar(id)} />
      {node}
    </>
  );
}

const NotaCelular = lazy(() => import("./celular/NotaCelular"));

export function NotaVer({ modelo, id }: { modelo: Modelo; id: string }) {
  return <VistaPorModo celular={<NotaCelular modelo={modelo} id={id} />} mesa={<NotaVerMesa modelo={modelo} id={id} />} />;
}

/** Enquanto carrega, se falhar ou se não existir; `null` quando há nota para mostrar. */
export function semNota(v: NotaTela): ReactNode {
  const { nota, n, M } = v;
  if (nota.isLoading) return <Spinner />;
  // UX-27: a nota não carregou (rede, 500); sem isto a tela dizia «Nota não encontrada», como se tivesse sido excluída.
  if (erroDoDetalhe(nota)) return <ErroCarregar q={nota} oque={`${M.artigo} ${M.nome}`} />;
  if (!n) return <Empty title="Nota não encontrada" text="Ela pode ter sido excluída." action={<Link to={M.rota} className="btn">Voltar</Link>} />;
  return null;
}

function NotaVerMesa({ modelo, id }: { modelo: Modelo; id: string }) {
  const v = useNotaVer(modelo, id);
  const { M, n, can, podeImp, podeEnviarEmail, toast, baixando, emissao, emitindo, setCancelando, setRegularizando, setSubstituindo, setCorrigindo, setVinculando, setEnviando, aba, setAba, configFiscal, vinculosNota, vinculoLigado, temVinculo, dentroPrazoSubstituicao, candidatas, podeSubstituir } = v;
  const antes = semNota(v);
  if (antes || !n) return antes;
  const aberta: NotaAberta = { ...v, ...acoesDaNota(v, n), n };
  const { emitida, abrirConciliar, emitir, whatsapp, copiarLink, d, t, editar, duplicar, excluir, baixarXML, baixarPDF } = aberta;
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={M.rota} className="back">
              <ArrowLeft className="ic sm" /> {M.titulo}
            </Link>
          </div>
          <h1>
            {M.nome} nº {n.numero} <Selo s={n.forma_emissao === 9 && n.status === "rascunho" ? { nome: "Em conting\u00eancia", cor: "amarelo" } : seloNota(n)} />
            {n.simulado && <span className="pill-t">simulação</span>}
            {n.servidor_reserva && <span className="pill-t">{n.servidor_reserva.autorizador}</span>}
          </h1>
          <small className="muted">
            Criada em {dataHoraBR(n.criado_em)} por {n.criado_por || "—"}
          </small>
        </div>
        <div className="actions">
          <FinanceiroNota modelo={modelo} id={id} />
          <AgendarRetorno tipo="tarefa" origemTipo="nota" origemId={id} className="btn ghost" titulo={`Tarefa sobre a ${M.nome} nº ${n.numero}`} />
          {n.editavel && can("fiscal.notas.emitir") && (
            <button className="btn" onClick={() => emissao.conferir(id)} data-testid="conferir-nota">
              <CheckCircle className="ic" />
              Conferir
            </button>
          )}
          {n.editavel && can("fiscal.notas.emitir") && (
            <button className="btn primary" onClick={emitir} disabled={emitindo || n.transmitindo} data-testid="emitir-nota">
              <PaperPlaneTilt className="ic" />
              {emitindo || n.transmitindo ? "Enviando à SEFAZ…" : n.status === "rejeitada" ? "Emitir novamente" : "Emitir"}
            </button>
          )}
          <Popover
            align="right"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} data-testid="menu-editar">
                Editar <DotsThree className="ic" />
              </button>
            )}
          >
            {(close) => (
              <>
                {can("fiscal.notas.editar") && (
                  <button className="it" onClick={() => (close(), editar())} data-testid="editar-nota">
                    <PencilSimple className="ic" />
                    Editar {M.nome}
                  </button>
                )}
                {can("fiscal.notas.criar") && (
                  <button className="it" disabled={Boolean(n.devolucao_venda_id || n.devolucao_compra_id)} title={n.devolucao_venda_id || n.devolucao_compra_id ? dicaDuplicarDevolucao : undefined} aria-describedby={n.devolucao_venda_id || n.devolucao_compra_id ? "duplicar-motivo" : undefined} onClick={() => (close(), duplicar())}>
                    <Copy className="ic" />
                    Duplicar {M.nome}
                    {(n.devolucao_venda_id || n.devolucao_compra_id) && <Motivo id="duplicar-motivo">{dicaDuplicarDevolucao}</Motivo>}
                  </button>
                )}
                <div className="sep" />
                {n.chave && (
                  <button className="it" onClick={() => (close(), emissao.consultar(id))} data-testid="consultar-sefaz">
                    <ArrowsClockwise className="ic" />
                    Consultar na SEFAZ
                  </button>
                )}
                {n.divergencia && can("fiscal.notas.emitir") && (
                  <button className="it" onClick={() => (close(), abrirConciliar())} data-testid="menu-conciliar">
                    <ArrowsClockwise className="ic" />
                    Conciliar chave
                  </button>
                )}
                {n.status === "autorizada" && can("fiscal.notas.cancelar") && (
                  <button className="it" disabled={!n.cancelavel} onClick={() => (close(), setCancelando(true))} data-testid="cancelar-nota">
                    <Prohibit className="ic" />
                    Cancelar {M.nome}
                  </button>
                )}
                {n.status === "autorizada" && !n.cancelavel && n.regularizavel && can("fiscal.notas.criar") && (
                  <button className="it" onClick={() => (close(), setRegularizando(true))} data-testid="regularizar-nota">
                    <Prohibit className="ic" />
                    Regularizar estoque
                  </button>
                )}
                {podeSubstituir && can("fiscal.notas.cancelar") && (
                  <button className="it" onClick={() => (close(), setSubstituindo(true))} data-testid="cancelar-por-substituicao">
                    <Prohibit className="ic" />
                    Cancelar por substituição
                  </button>
                )}
                {modelo === 55 && n.status === "autorizada" && can("fiscal.notas.emitir") && (
                  <button className="it" disabled={!n.corrigivel} onClick={() => (close(), setCorrigindo(true))} data-testid="carta-correcao">
                    <Envelope className="ic" />
                    Carta de correção
                  </button>
                )}
                {n.status === "autorizada" && (vinculoLigado || temVinculo) && can("fiscal.notas.emitir") && (
                  <button className="it" onClick={() => (close(), setVinculando(true))} data-testid="vinculo-pagamento">
                    <LinkSimple className="ic" />
                    Vínculo de pagamento
                  </button>
                )}
                {/* UX-27: sem isto a entrada «Vínculo de pagamento» (chave desligada) ou «Cancelar por substituição» sumia calada */}
                {n.status === "autorizada" && !vinculoLigado && can("fiscal.notas.emitir") && <ErroApoio consultas={[[configFiscal, OQUE.configFiscal], [vinculosNota, OQUE.vinculosPagamento]]} />}
                {dentroPrazoSubstituicao && !n.contingencia_substituta_id && can("fiscal.notas.cancelar") && <ErroOpcoes q={candidatas} oque="as notas substitutas" />}
                {can("fiscal.notas.excluir") && n.editavel && (
                  <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), excluir())}>
                    <Trash className="ic" />
                    Excluir rascunho
                  </button>
                )}
              </>
            )}
          </Popover>
          <Popover
            align="right"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="btn" onClick={toggle} aria-expanded={open}>
                Compartilhar <DotsThree className="ic" />
              </button>
            )}
          >
            {(close) => (
              <>
                {podeEnviarEmail && (
                  <button className="it" disabled={!emitida} onClick={() => (close(), setEnviando(true))} data-testid="enviar-email">
                    <Envelope className="ic" />
                    Por e-mail
                  </button>
                )}
                <button className="it" disabled={!emitida} onClick={() => (close(), whatsapp())}>
                  <WhatsappLogo className="ic" />
                  Por WhatsApp
                </button>
                <button className="it" disabled={!emitida} onClick={() => (close(), copiarLink())} data-testid="copiar-link">
                  <LinkSimple className="ic" />
                  Copiar link do DANFE
                </button>
                <div className="sep" />
                {podeImp && (
                  <button className="it" onClick={() => (close(), imprimirDanfe(modelo, [id], avisoPopupBloqueado(toast)))} data-testid="imprimir-danfe">
                    <Printer className="ic" />
                    Imprimir DANFE
                  </button>
                )}
                {podeImp && (
                  <button className="it" disabled={baixando} onClick={() => (close(), baixarPDF())}>
                    <DownloadSimple className="ic" />
                    Baixar PDF
                  </button>
                )}
                <button className="it" disabled={n.editavel || baixando} onClick={() => (close(), baixarXML())}>
                  <DownloadSimple className="ic" />
                  Baixar XML
                </button>
              </>
            )}
          </Popover>
        </div>
      </div>
      <AvisosDaNota v={aberta} />
      <div className="ped-ver">
        <div>
          <div className="ped-card reveal">
            <div className="top">
              <div>
                <small>
                  {M.nome} Nº {n.numero} · série {n.serie}
                </small>
                <b>{dataHoraBR(n.emissao)}</b>
              </div>
            </div>
            <div className="valor num">
              <sup>R$</sup>
              {virgula(t.total)}
            </div>
            <dl className="kv-l" style={{ marginTop: 12 }}>
              <dt>Situação</dt>
              <dd>{n.forma_emissao === 9 && n.status === "rascunho" ? "Em conting\u00eancia" : seloNota(n).nome}</dd>
              <dt>Destinatário</dt>
              <dd>{d?.nome || "Consumidor não identificado"}</dd>
              {n.devolucao_venda_id && can("vendas.devolucoes.ver") && (
                <><dt>Origem</dt><dd><Link to="/vendas/devolucoes" search={{ devolucao: n.devolucao_venda_id } as never}>Ver devolução de venda</Link></dd></>
              )}
              {n.compra_da_devolucao_id && can("estoque.compras.ver") && (
                <><dt>Origem</dt><dd><Link to="/estoque/compras-produtos" search={{ compra: n.compra_da_devolucao_id, devolucao: n.devolucao_compra_id } as never}>Ver devolução ao fornecedor</Link></dd></>
              )}
              {n.pedido_id && (
                <>
                  <dt>Venda</dt>
                  <dd>
                    <Link to="/vendas/$id" params={{ id: n.pedido_id }}>
                      #{n.pedido_numero}
                    </Link>
                  </dd>
                </>
              )}
              <dt>Operação</dt>
              <dd>{n.tipo_operacao === 1 ? "Saída" : "Entrada"}</dd>
              <dt>Loja</dt>
              <dd>{n.loja_nome}</dd>
              <dt>Ambiente</dt>
              <dd>{n.ambiente === 1 ? "Produção" : "Homologação"}</dd>
              <dt>Atualizada em</dt>
              <dd>{dataHoraBR(n.atualizado_em)}</dd>
            </dl>
          </div>
        </div>
        <div>
          <TarefasDaConta origemTipo="nota" origemId={id} />
          <Tabs
            className="reveal"
            value={aba}
            onChange={setAba}
            items={[
              { value: "destinatario", label: "Destinatário" },
              { value: "produtos", label: "Produtos", count: n.itens.length },
              { value: "transporte", label: "Transporte" },
              { value: "detalhes", label: "Detalhes" },
              { value: "envios", label: "Envios" },
              { value: "historico", label: "Histórico" },
            ]}
          />
          <div className="ped-card" style={{ marginTop: 12 }}>
            <ConteudoDaAba v={aberta} aba={aba} />
          </div>
        </div>
      </div>
      <JanelasDaNota v={aberta} />
    </>
  );
}
