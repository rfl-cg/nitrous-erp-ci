import { ehSemPermissao, msgErro } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { Copy, Envelope, Link as LinkIcon } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { QR } from "../../ui/QR";
import { ConectarNaCentral } from "../integracoes/ConectarNaCentral";
import { Button, Field, Input, Modal, useConfirm, useToast } from "../../ui/ui";
import { useModoUI } from "../../shell/modo-ui";
import { useFecharComPergunta } from "../../ui/celular/useFecharComPergunta";
import { comBoletoOuPix } from "./comum";
import { ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { useCopiar } from "../../ui/useCopiar";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { CarregarMais } from "../../ui/ListaCartoes";
import { MaquininhaPoint } from "./MaquininhaPoint";
import "./pix.css";

// MP-01: link de pagamento do Mercado Pago (Pix e cartão, em página hospedada por eles) para uma conta a receber. O cliente paga lá;
// o Nitrous nunca recebe dado de cartão. O pagamento aprovado baixa o recebimento sozinho (aviso do Mercado Pago + consulta).

type Link = Schemas["MPLink"];

const SITUACAO: Record<string, { rotulo: string; classe: string }> = {
  ativa: { rotulo: "Aguardando pagamento", classe: "s-info" },
  paga: { rotulo: "Paga e baixada", classe: "s-ok" },
  conferencia: { rotulo: "Requer conferência", classe: "s-wait" },
  expirada: { rotulo: "Expirada", classe: "s-draft" },
  cancelada: { rotulo: "Cancelada", classe: "s-cancel" },
};


/** `abertura` muda quando a janela que o contém é fechada: o erro e o e-mail digitado não voltam na abertura seguinte.
 *  `confirmarNoCelular` liga, no celular, as perguntas antes de gerar, enviar, cobrar ou descartar o digitado. Só a janela de Pix
 *  do financeiro pede; o pedido de venda e a conciliação de cartões seguem sem elas. */
export function LinkMercadoPago({ lancamentoId, abertura = 0, confirmarNoCelular = false }: { lancamentoId: string; abertura?: number; confirmarNoCelular?: boolean }) {
  return (
    <>
      <LinkPagamento lancamentoId={lancamentoId} abertura={abertura} confirmarNoCelular={confirmarNoCelular} />
      <MaquininhaPoint lancamentoId={lancamentoId} abertura={abertura} confirmarNoCelular={confirmarNoCelular} />
    </>
  );
}

function LinkPagamento({ lancamentoId, abertura, confirmarNoCelular }: { lancamentoId: string; abertura: number; confirmarNoCelular: boolean }) {
  const [copiarComAviso] = useCopiar();
  const can = useCan();
  const perguntar = useModoUI() === "celular" && confirmarNoCelular;
  const toast = useToast();
  const { confirm, node: confirmacao } = useConfirm();
  const copiar = (texto: string, ok: string) => copiarComAviso(texto, { ok, falha: "Não foi possível copiar. Selecione o link e copie com Ctrl+C." });
  const qc = useQueryClient();
  const [acaoAtual, setAcaoAtual] = useEstadoDaTela(`fin-mp-link:${lancamentoId}:acao`, "");
  const [erro, setErro] = useEstadoDaTela(`fin-mp-link:${lancamentoId}:erro`, "");
  useReiniciarNaTela(`fin-mp-link:${lancamentoId}:abertura`, [abertura], () => setErro(""));
  const chave = ["mp-links", lancamentoId];
  const links = useQuery({ queryKey: chave, queryFn: () => api.call(api.client.GET("/financeiro/lancamentos/{id}/mercado-pago", { params: { path: { id: lancamentoId } } })) });
  // erro-silencioso: só o aviso «não está conectado»; sem ele o «Gerar link» segue na tela e a API recusa com a mesma orientação, mostrada em mp-link-erro
  const estado = useQuery({ queryKey: ["mp-estado"], queryFn: () => api.call(api.client.GET("/financeiro/mercado-pago")), enabled: can("integracoes.ver"), staleTime: 30_000 });
  const podeCobrar = can("integracoes.mercadopago.cobrar");
  // TD-ERRO-LISTAS-d: sem isto a falha parecia «nenhum link» e oferecia gerar outro por cima do que já existe
  const falhou = estadoDaLista(links, false) === "erro" && !ehSemPermissao(links.error);
  const enviarAcao = useAcaoUnicaDaTela(`fin-mp-link:${lancamentoId}`, async (nome: string, fn: () => Promise<unknown>) => {
    setAcaoAtual(nome);
    try {
      await fn();
      await qc.invalidateQueries({ queryKey: chave });
    } finally {
      setAcaoAtual("");
    }
  });
  const ocupado = enviarAcao.ocupado ? acaoAtual || "enviando" : "";
  if (!podeCobrar && !links.data?.length && !falhou) return null;
  // o dinheiro sem baixa vem primeiro: é o que prende a conta
  const atual: Link | undefined = links.data?.find((l) => l.sem_baixa) ?? links.data?.find((l) => l.situacao === "ativa") ?? links.data?.[0];
  const naoConectado = estado.data && !estado.data.conectado;

  async function rodar(nome: string, fn: () => Promise<unknown>) {
    if (enviarAcao.ocupado) return;
    setErro("");
    try {
      await enviarAcao.executar(nome, fn);
    } catch (e) {
      setErro(msgErro(e, "Não foi possível concluir."));
    }
  }
  const gerar = async () => {
    if (enviarAcao.ocupado) return;
    if (perguntar && !(await confirm("Gerar link de pagamento?", "Será criado um link de pagamento no Mercado Pago para o saldo desta conta.", "Gerar link", false, "Cancelar", true))) return;
    setErro("");
    try {
      await comBoletoOuPix(confirm, async (confirmar) => {
        await enviarAcao.executar("gerar", () =>
          api.call(api.client.POST("/financeiro/mercado-pago/links", { body: { lancamento_id: lancamentoId, confirmar_boleto_pix_em_aberto: confirmar || undefined } })),
        );
        return true;
      });
    } catch (e) {
      setErro(msgErro(e, "Não foi possível concluir."));
    }
  };
  const consultar = (l: Link) =>
    rodar("consultar", async () => {
      const r = await api.call(api.client.POST("/financeiro/mercado-pago/links/{id}/consultar", { params: { path: { id: l.id } } }));
      toast(r.situacao === "paga" ? "Pagamento confirmado e baixado no recebimento" : r.situacao === "conferencia" ? "O pagamento requer conferência" : "O Mercado Pago ainda não confirmou o pagamento");
      await qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em pages/financeiro/Lancamentos.tsx
    });
  const cancelar = (l: Link) => rodar("cancelar", () => api.call(api.client.POST("/financeiro/mercado-pago/links/{id}/cancelar", { params: { path: { id: l.id } } })));

  return (
    <div className="pix-dinamico mp-link" data-testid="mp-link">
      <div className="mp-link-cab">
        <b>Link de pagamento (Mercado Pago)</b>
        <small>Pix ou cartão na página do Mercado Pago. O cartão nunca passa pelo Nitrous.</small>
      </div>
      {naoConectado && (
        <p className="pix-vazio" data-testid="mp-link-conectar">
          <ConectarNaCentral app="mp" nome="o Mercado Pago" testid="mp-link-conectar-btn">O Mercado Pago não está conectado. </ConectarNaCentral>
        </p>
      )}
      <ErroOpcoes q={links} oque="os links de pagamento" />
      {(!atual || atual.situacao === "expirada" || atual.situacao === "cancelada" || (!!atual.resolvido_motivo && !atual.sem_baixa && atual.situacao === "conferencia")) && podeCobrar && !naoConectado && !falhou && (
        <Button onClick={gerar} disabled={!!ocupado} carregando={ocupado === "gerar"} data-testid="mp-link-gerar">
          <LinkIcon className="ic" /> Gerar link de pagamento
        </Button>
      )}
      {erro && (
        <p className="pix-vazio" role="alert" data-testid="mp-link-erro">
          {erro}
        </p>
      )}
      {atual && (
        <div className="pix-box">
          {atual.situacao === "ativa" && (
            <div className="pix-qr">
              <QR texto={atual.link} tamanho={160} alt="QR code do link de pagamento" />
            </div>
          )}
          <div className="pix-info">
            <small>
              Valor <b>{brl(atual.valor)}</b> · <span className={`status ${SITUACAO[atual.situacao]?.classe ?? ""}`} data-testid="mp-link-situacao">{SITUACAO[atual.situacao]?.rotulo ?? atual.situacao}</span>
            </small>
            {atual.situacao === "ativa" && <textarea className="pix-code" readOnly value={atual.link} aria-label="Link de pagamento" data-testid="mp-link-url" onFocus={(e) => e.currentTarget.select()} />}
            {atual.sem_baixa && <Recebido link={atual} />}
            {atual.mensagem && (
              <p className="pix-vazio" data-testid="mp-link-mensagem">
                {atual.mensagem}
              </p>
            )}
            {atual.resolvido_motivo && <small data-testid="mp-link-resolvido">Já resolvido: {atual.resolvido_motivo}</small>}
            {atual.taxa && <small>Taxa do Mercado Pago neste pagamento: {brl(atual.taxa)}</small>}
            <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
              {atual.situacao === "ativa" && (
                <button className="btn" onClick={() => copiar(atual.link, "Link copiado.")}>
                  <Copy className="ic" /> Copiar link
                </button>
              )}
              {(atual.situacao === "ativa" || atual.situacao === "conferencia" || atual.sem_baixa) && can("financeiro.baixar") && (
                <Button onClick={() => consultar(atual)} disabled={!!ocupado} carregando={ocupado === "consultar"} data-testid="mp-link-consultar">
                  Consultar pagamento
                </Button>
              )}
              {atual.sem_baixa && can("financeiro.baixar") && <JaResolvi link={atual} confirmarNoCelular={confirmarNoCelular} />}
              {atual.situacao === "ativa" && podeCobrar && (
                <Button onClick={() => cancelar(atual)} disabled={!!ocupado} carregando={ocupado === "cancelar"} data-testid="mp-link-cancelar">
                  Cancelar link
                </Button>
              )}
            </div>
            {atual.situacao === "ativa" && <EnviarLink key={atual.id} linkId={atual.id} abertura={abertura} confirmarNoCelular={confirmarNoCelular} />}
          </div>
        </div>
      )}
      {confirmacao}
    </div>
  );
}

/** Envia ao cliente, por e-mail, o link ativo (modelo «Link de pagamento»). A mesma permissão de enviar uma cobrança; o servidor confere. */
function EnviarLink({ linkId, abertura, confirmarNoCelular }: { linkId: string; abertura: number; confirmarNoCelular: boolean }) {
  const can = useCan();
  const perguntar = useModoUI() === "celular" && confirmarNoCelular;
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node: confirmacao } = useConfirm();
  const [para, setPara] = useEstadoDaTela(`fin-mp-link-enviar:${linkId}:para`, "");
  const [erro, setErro] = useEstadoDaTela(`fin-mp-link-enviar:${linkId}:erro`, "");
  useReiniciarNaTela(`fin-mp-link-enviar:${linkId}:abertura`, [abertura], () => (setPara(""), setErro("")));
  const enviarEmail = useAcaoUnicaDaTela(`fin-mp-link-enviar:${linkId}`, async () => {
    setErro("");
    try {
      const r = await api.call(api.client.POST("/financeiro/mercado-pago/links/{id}/enviar-email", { params: { path: { id: linkId } }, body: { para: para.trim() || undefined } }));
      if (r.sem_email) toast("O envio de e-mail não está configurado neste ambiente. Copie o link e envie por outro canal.", "erro");
      else toast(`Link enviado para ${r.para}.`);
      await qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: histórico de envios do lançamento
    } catch (e) {
      setErro(msgErro(e, "Não foi possível enviar o e-mail."));
    }
  });
  const enviando = enviarEmail.ocupado;
  if (!can("financeiro.receber.cobrar|financeiro.receber.editar") || !can("financeiro.receber.ver")) return null;
  const enviar = async () => {
    if (enviando) return;
    if (perguntar) {
      const destino = para.trim() ? `para ${para.trim()}` : "para o e-mail do cliente";
      if (!(await confirm("Enviar link por e-mail?", `O link de pagamento desta conta será enviado ${destino}.`, "Enviar link", false, "Cancelar", true))) return;
    }
    await enviarEmail.executar();
  };
  return (
    <div className="pix-email">
      <Field label="Enviar o link por e-mail" error={erro} hint="Vazio = o e-mail do cliente">
        <Input value={para} onChange={(e) => (setPara(e.target.value), setErro(""))} placeholder="cliente@exemplo.com.br" kind="email" data-testid="mp-link-email" />
      </Field>
      <Button onClick={enviar} disabled={enviando} carregando={enviando} data-testid="mp-link-enviar">
        <Envelope className="ic" /> Enviar link
      </Button>
      {confirmacao}
    </div>
  );
}

/** O que chegou e ainda não foi baixado, ao lado do valor do link. */
function Recebido({ link }: { link: Link }) {
  return (
    <small data-testid="mp-link-recebido">
      Recebido sem baixa: <b>{link.recebidos.map((p) => brl(p.valor)).join(" + ")}</b>
      {link.recebidos.length > 1 ? ` (${link.recebidos.length} pagamentos)` : ""}
    </small>
  );
}

/** MP-04: a pessoa informa o que fez com o dinheiro que não vai virar baixa. Não movimenta nada; fica na auditoria. */
function JaResolvi({ link, confirmarNoCelular = false }: { link: Link; confirmarNoCelular?: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const perguntar = useModoUI() === "celular" && confirmarNoCelular;
  const prefixo = `fin-mp-link-resolver:${link.id}`;
  const [aberto, setAberto] = useEstadoDaTela(`${prefixo}:aberto`, false);
  const [motivo, setMotivo] = useEstadoDaTela(`${prefixo}:motivo`, "");
  const [erro, setErro] = useEstadoDaTela(`${prefixo}:erro`, "");
  const fecharLimpo = () => {
    setAberto(false);
    setMotivo("");
    setErro("");
  };
  const guarda = useFecharComPergunta(perguntar && aberto && !!motivo.trim(), fecharLimpo);
  // sem as perguntas (venda e conciliação), fechar só recolhe a janela: o motivo digitado continua lá, como sempre
  const fechar = perguntar ? guarda.pedir : () => setAberto(false);
  // o que estava na tela quando a pessoa abriu; depois de um conflito, o que a lista recarregada mostrar
  const [fotografia, setVistos] = useState<string[] | null>(null);
  const agora = link.recebidos.map((p) => p.pagamento_id);
  const vistos = fotografia ?? agora;
  const atualizar = () => Promise.all([["mp-links", link.lancamento_id], PENDENTES_LINK].map((queryKey) => qc.invalidateQueries({ queryKey })));
  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela(prefixo, async () => {
    if (!motivo.trim()) return setErro("Informe o que foi feito com o dinheiro.");
    setErro("");
    try {
      await api.call(api.client.POST("/financeiro/mercado-pago/links/{id}/resolver", { params: { path: { id: link.id } }, body: { motivo: motivo.trim(), pagamentos: vistos } }));
      fecharLimpo();
      toast("Pagamento marcado como resolvido.");
      await atualizar();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível concluir."));
      // 409: entrou ou saiu um pagamento; recarrega para a pessoa ver os valores de agora
      await atualizar();
      setVistos(null);
    }
  });
  return (
    <>
      <Button onClick={() => (setErro(""), setVistos(agora), setAberto(true))} data-testid="mp-link-resolver">
        Pagamento já resolvido
      </Button>
      <Modal
        open={aberto}
        onClose={fechar}
        title="Pagamento já resolvido"
        footer={
          <>
            <Button onClick={fechar}>Voltar</Button>
            <Button onClick={salvar} disabled={salvando} carregando={salvando} data-testid="mp-link-resolver-confirmar">
              Marcar como resolvido
            </Button>
          </>
        }
      >
        <span ref={guarda.ref} hidden />
        {guarda.node}
        <p>Use quando o valor já teve destinação sem baixa nesta conta. Esta ação não movimenta dinheiro nem baixa a conta.</p>
        <p data-testid="mp-link-resolver-valores">
          Link de <b>{brl(link.valor)}</b>
        </p>
        <Recebido link={link} />
        <Field label="Providência adotada" req error={erro}>
          <Input value={motivo} onChange={(e) => setMotivo(e.target.value)} maxLength={300} placeholder="Ex.: devolvido em dinheiro ao cliente" data-testid="mp-link-motivo" />
        </Field>
      </Modal>
    </>
  );
}

const PENDENTES_LINK = ["mp-links-pendentes"];

/** Dinheiro recebido por link e sem baixa, inclusive de conta cancelada ou excluída. Sem nenhum, não aparece. */
export function PendenciasLink() {
  const can = useCan();
  const qc = useQueryClient();
  const [ocupadoId, setOcupadoId] = useEstadoDaTela("fin-mp-link-pendencias:id", "");
  const [erro, setErro] = useState("");
  // paginada em qualquer tela: é a saída das contas presas, então nada pode ficar de fora por teto
  const dados = useListaPaginada(PENDENTES_LINK, (page, per_page) => api.call(api.client.GET("/financeiro/mercado-pago/links/pendentes", { params: { query: { page, per_page } } })), {
    enabled: can("financeiro.receber.ver"),
    porPagina: 30,
  });
  const consultarAcao = useAcaoUnicaDaTela("fin-mp-link-pendencias:consultar", async (id: string) => {
    setOcupadoId(id);
    setErro("");
    try {
      await api.call(api.client.POST("/financeiro/mercado-pago/links/{id}/consultar", { params: { path: { id } } }));
    } catch (e) {
      setErro(msgErro(e, "Não foi possível concluir."));
    } finally {
      await qc.invalidateQueries({ queryKey: PENDENTES_LINK });
      setOcupadoId("");
    }
  });
  const ocupado = consultarAcao.ocupado ? ocupadoId : "";
  if (dados.isError && !dados.data) return <ErroOpcoes q={dados} oque="os pagamentos por link sem baixa" />;
  if (!dados.data?.items.length) return null;
  const consultar = (id: string) => consultarAcao.executar(id);
  return (
    <div className="pix-dinamico mp-link" data-testid="mp-link-pendencias">
      <div className="mp-link-cab">
        <b>Links de pagamento: recebido sem baixa ({dados.data.total})</b>
        <small>Baixe a conta, devolva no Mercado Pago ou marque como resolvido.</small>
      </div>
      {dados.data.items.map((l) => (
        <div className="pix-info" key={l.id} data-testid="mp-link-pendente">
          <b>
            Conta nº {l.conta_numero}
            {l.conta_descricao ? ` · ${l.conta_descricao}` : ""}
            {l.conta_excluida ? " (excluída)" : l.conta_cancelada ? " (cancelada)" : ""}
          </b>
          <small>
            Valor do link <b>{brl(l.valor)}</b>
          </small>
          <Recebido link={l} />
          {l.mensagem && <p className="pix-vazio">{l.mensagem}</p>}
          {can("financeiro.baixar") && (
            <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
              <Button onClick={() => consultar(l.id)} disabled={!!ocupado} carregando={ocupado === l.id} data-testid="mp-link-consultar">
                Consultar pagamento
              </Button>
              <JaResolvi link={l} />
            </div>
          )}
        </div>
      ))}
      <CarregarMais lista={dados} />
      {erro && (
        <p className="pix-vazio" role="alert" data-testid="mp-link-erro">
          {erro}
        </p>
      )}
    </div>
  );
}
