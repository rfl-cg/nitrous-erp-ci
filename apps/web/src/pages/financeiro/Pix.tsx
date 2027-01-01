import { msgErro } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { Check, Copy, Envelope, Info } from "@phosphor-icons/react";
import { IconSwap } from "../../ui/IconSwap";
import { useCopiar } from "../../ui/useCopiar";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { QR } from "../../ui/QR";
import { Field, Input, Modal, Spinner, useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { useModoUI } from "../../shell/modo-ui";
import { useFecharComPergunta } from "../../ui/celular/useFecharComPergunta";
import { comLinkAtivo } from "./comum";
import { LinkMercadoPago } from "./LinkMercadoPago";
import "./pix.css";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";

export type PixCobranca = Schemas["PixCobranca"];
type PixIn = Schemas["PixInput"];

/** Gera o Pix copia e cola (QR estático). `entrada` nulo = não gera. Refaz quando a entrada muda. */
export function usePix(entrada: PixIn | null) {
  return useQuery({
    queryKey: ["pix", entrada],
    enabled: !!entrada,
    retry: false,
    staleTime: 0,
    gcTime: 0,
    queryFn: () => api.call(api.client.POST("/financeiro/pix", { body: entrada as PixIn })),
  });
}

/** Avisos do copia e cola Pix (mesmo texto de antes da unificação com `ui/useCopiar`). */
const OPCOES_COPIA = { ok: "Código Pix copiado.", falha: "Não foi possível copiar. Selecione o código e copie com Ctrl+C." };
export const msgPix = (e: unknown) => (msgErro(e, "Não foi possível gerar o Pix."));


/** QR + valor + "copia e cola" de uma cobrança Pix pronta. */
export function PixCartao({ c, tamanho = 200 }: { c: PixCobranca; tamanho?: number }) {
  const [copiar, copiado] = useCopiar();
  return (
    <div className="pix-box" data-testid="pix-cartao">
      <div className="pix-qr">
        <QR texto={c.copia_e_cola} tamanho={tamanho} alt="QR code do Pix" />
      </div>
      <div className="pix-info">
        <div>
          <small>Valor</small>
          <div className="pix-valor" data-testid="pix-valor">
            {brl(c.valor)}
          </div>
        </div>
        <small>
          Recebimento em <b>{c.conta_nome}</b> · chave {c.chave_mascarada}
          <br />
          Aparece para o pagador como {c.beneficiario}
        </small>
        <label>
          <small>Pix copia e cola</small>
          <textarea className="pix-code" readOnly value={c.copia_e_cola} aria-label="Pix copia e cola" data-testid="pix-copia-cola" onFocus={(e) => e.currentTarget.select()} />
        </label>
        <div>
          <button className="btn" onClick={() => copiar(c.copia_e_cola, OPCOES_COPIA)} data-testid="pix-copiar">
            <IconSwap on={copiado} a={<Copy className="ic" />} b={<Check className="ic" />} /> Copiar código
          </button>
        </div>
      </div>
    </div>
  );
}

export function PixAviso() {
  return (
    <div className="pix-aviso">
      <Info className="ic" />
      <span>Pix estático: o sistema não recebe aviso do banco. Confira o valor no aplicativo ou no extrato antes de confirmar o recebimento.</span>
    </div>
  );
}

/** Pix dinâmico pela API do banco (F-20): o banco avisa o pagamento e o Nitrous baixa sozinho quando o valor confere. */
function PixDinamico({ lancamentoId, abertura }: { lancamentoId: string; abertura: number }) {
  const toast = useToast();
  const [copiar, copiado] = useCopiar();
  const can = useCan();
  const celular = useModoUI() === "celular";
  const [pix, setPix] = useState<Schemas["BancoAPIPix"] | null>(null);
  const [erro, setErro] = useEstadoDaTela(`fin-pix-dinamico:${lancamentoId}:erro`, "");
  useReiniciarNaTela(`fin-pix-dinamico:${lancamentoId}:abertura`, [abertura], () => setErro(""));
  const { confirm, node: confirmacao } = useConfirm();
  const enviarDinamico = useAcaoUnicaDaTela(`fin-pix-dinamico:${lancamentoId}`, async (fn: () => Promise<Schemas["BancoAPIPix"] | null>) => {
    const r = await fn();
    if (r) setPix(r); // null: a pessoa não confirmou
  });
  const ocupado = enviarDinamico.ocupado;
  const gerar = async () => {
    if (ocupado) return;
    if (celular && !(await confirm("Gerar Pix dinâmico pelo banco?", "Uma cobrança Pix com baixa automática será registrada no banco para esta conta.", "Gerar Pix", false, "Cancelar", true))) return;
    setErro("");
    try {
      await comLinkAtivo(confirm, "Emitir", async (confirmar) => {
        await enviarDinamico.executar(() => api.call(api.client.POST("/financeiro/pix-api", { body: { lancamento_id: lancamentoId, confirmar_link_pagamento_ativo: confirmar || undefined } })));
        return true;
      });
    } catch (e) {
      setErro(msgPix(e));
    }
  };
  const consultar = async () => {
    if (ocupado || !pix) return;
    setErro("");
    try {
      await enviarDinamico.executar(async () => {
        const r = await api.call(api.client.POST("/financeiro/pix-api/{id}/consultar", { params: { path: { id: pix.id } } }));
        toast(r.situacao === "paga" ? "Pix pago e baixado no recebimento" : "O banco ainda não confirmou o pagamento");
        return r;
      });
    } catch (e) {
      setErro(msgPix(e));
    }
  };
  return (
    <div className="pix-dinamico" data-testid="pix-dinamico">
      {!pix && (
        <button className="btn" onClick={gerar} disabled={ocupado} data-testid="pix-dinamico-gerar">
          Gerar Pix dinâmico pelo banco (baixa automática)
        </button>
      )}
      {erro && <p className="pix-vazio" role="alert" data-testid="pix-dinamico-erro">{erro}</p>}
      {pix && (
        <div className="pix-box">
          <div className="pix-qr">
            <QR texto={pix.copia_e_cola} tamanho={180} alt="QR code do Pix dinâmico" />
          </div>
          <div className="pix-info">
            <small>
              Valor <b>{brl(pix.valor)}</b> · {pix.situacao === "paga" ? "pago" : pix.situacao === "ativa" ? "aguardando pagamento" : pix.situacao}
            </small>
            <textarea className="pix-code" readOnly value={pix.copia_e_cola} aria-label="Pix dinâmico copia e cola" data-testid="pix-dinamico-copia" onFocus={(e) => e.currentTarget.select()} />
            <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
              <button className="btn" onClick={() => copiar(pix.copia_e_cola, OPCOES_COPIA)}>
                <IconSwap on={copiado} a={<Copy className="ic" />} b={<Check className="ic" />} /> Copiar código
              </button>
              {pix.situacao === "ativa" && can("financeiro.baixar") && (
                <button className="btn" onClick={consultar} disabled={ocupado} data-testid="pix-dinamico-consultar">
                  Consultar pagamento
                </button>
              )}
            </div>
          </div>
        </div>
      )}
      {confirmacao}
    </div>
  );
}

/** MP-04d: o Pix estático aparece sem pedir nada; com link de pagamento ainda ativo na conta, o aviso diz o risco. */
function AvisoLinkAtivo({ lancamentoId }: { lancamentoId: string }) {
  // mesma consulta do bloco do link logo abaixo (mesma chave)
  // erro-silencioso: é só o aviso; o bloco do link mostra a falha desta mesma consulta
  const links = useQuery({ queryKey: ["mp-links", lancamentoId], queryFn: () => api.call(api.client.GET("/financeiro/lancamentos/{id}/mercado-pago", { params: { path: { id: lancamentoId } } })) });
  const recebido = links.data?.some((l) => l.sem_baixa);
  if (!recebido && !links.data?.some((l) => l.situacao === "ativa")) return null;
  return (
    <div className="pix-aviso" role="alert" data-testid="pix-link-ativo">
      <Info className="ic" />
      <span>
        {recebido
          ? "Esta conta já recebeu um pagamento pelo link, ainda sem baixa: confira antes de cobrar novamente."
          : "Há um link de pagamento ativo nesta conta: se o cliente pagar o link e o Pix, o valor entra em duplicidade."}
      </span>
    </div>
  );
}

/** Gerar Pix de uma conta a receber: QR do saldo, copia e cola e envio por e-mail. */
export function PixModal({ lancamento, onClose, onBaixar }: { lancamento: { id: string; numero: number; saldo: string }; onClose: () => void; onBaixar?: () => void }) {
  const toast = useToast();
  const can = useCan();
  const celular = useModoUI() === "celular";
  const podeEnviar = can("financeiro.receber.cobrar|financeiro.receber.editar"); // SEG-44: o envio por e-mail exige cobrar ou editar (o service confere o mesmo)
  const pix = usePix({ lancamento_id: lancamento.id });
  const prefixo = `fin-pix:${lancamento.id}`;
  const [para, setPara] = useEstadoDaTela(`${prefixo}:para`, "");
  const [erro, setErro] = useEstadoDaTela(`${prefixo}:erro`, "");
  const { confirm, node: confirmacao } = useConfirm();
  useReiniciarAoTrocar(para, () => { setErro(""); });
  // cada abertura começa sem o erro e o e-mail da anterior; girar o aparelho não conta como fechar
  const [abertura, setAbertura] = useEstadoDaTela(`${prefixo}:abertura`, 0);
  const descartar = () => {
    setPara("");
    setErro("");
    setAbertura((n) => n + 1);
  };
  const fecharLimpo = () => {
    descartar();
    onClose();
  };
  const guarda = useFecharComPergunta(celular && !!para.trim(), fecharLimpo);
  const enviarEmail = useAcaoUnicaDaTela(`fin-pix-enviar:${lancamento.id}`, async (confirmar: boolean) => {
    const r = await api.call(
      api.client.POST("/financeiro/contas-a-receber/{id}/enviar-pix", {
        params: { path: { id: lancamento.id } },
        body: { para: para.trim() || undefined, confirmar_link_pagamento_ativo: confirmar || undefined },
      }),
    );
    if (r.sem_email) toast("O envio de e-mail não está configurado neste ambiente. Copie o código e envie por outro canal.", "erro");
    else {
      setPara("");
      toast(`Pix enviado para ${r.para}.`);
    }
  });
  const enviando = enviarEmail.ocupado;
  const enviar = async () => {
    if (enviando) return;
    if (celular) {
      const destino = para.trim() ? `para ${para.trim()}` : "para o e-mail do cliente";
      if (!(await confirm("Enviar Pix por e-mail?", `O código Pix desta conta será enviado ${destino}.`, "Enviar Pix", false, "Cancelar", true))) return;
    }
    setErro("");
    try {
      await comLinkAtivo(confirm, "Enviar", async (confirmar) => {
        await enviarEmail.executar(confirmar);
        return true;
      });
    } catch (e) {
      setErro(msgPix(e));
    }
  };
  return (
    <Modal
      open
      onClose={guarda.pedir}
      title={`Pix da conta nº ${lancamento.numero}`}
      footer={
        <>
          <button className="btn" onClick={guarda.pedir}>
            Fechar
          </button>
          {onBaixar && pix.data && (
            <button className="btn primary" onClick={() => (descartar(), onBaixar())} data-testid="pix-baixar">
              Dar baixa no recebimento
            </button>
          )}
        </>
      }
    >
      {pix.isLoading && <Spinner />}
      <span ref={guarda.ref} hidden />
      {guarda.node}
      {pix.isError && (
        <p className="pix-vazio" data-testid="pix-erro">
          {msgPix(pix.error)}
        </p>
      )}
      {pix.data && (
        <div style={{ display: "grid", gap: 14 }}>
          <PixCartao c={pix.data} />
          <PixAviso />
          <AvisoLinkAtivo lancamentoId={lancamento.id} />
          <PixDinamico lancamentoId={lancamento.id} abertura={abertura} />
          {podeEnviar && (
            <div className="pix-email">
              <Field label="Enviar por e-mail" error={erro} hint="Vazio = o e-mail do cliente">
                <Input kind="email" value={para} onChange={(e) => setPara(e.target.value)} placeholder="cliente@exemplo.com.br" />
              </Field>
              <button className="btn" onClick={enviar} disabled={enviando} data-testid="pix-enviar">
                <Envelope className="ic" /> Enviar
              </button>
            </div>
          )}
        </div>
      )}
      {/* o link do Mercado Pago não depende da chave Pix da conta: aparece mesmo quando o Pix estático não pôde ser gerado */}
      {!pix.isLoading && (
        <div style={{ marginTop: pix.data ? 14 : 12 }}>
          <LinkMercadoPago lancamentoId={lancamento.id} abertura={abertura} confirmarNoCelular />
        </div>
      )}
      {confirmacao}
    </Modal>
  );
}
