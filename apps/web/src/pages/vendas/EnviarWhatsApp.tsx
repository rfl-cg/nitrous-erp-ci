import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../../lib/erro";
import { useIntencao } from "../../lib/idempotencia";
import { api } from "../../lib/session";
import { Field, Input, Modal, useToast } from "../../ui/ui";
import { SeletorModeloDocumento, type EscolhaModeloOficial } from "../../ui/ModeloOficialCampos";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import type { Etapa } from "./comum";

// CH: envia o PDF do orçamento ou da venda ao cliente pelo canal de WhatsApp da empresa (fila da mensageria: consentimento,
// horário de silêncio e limites valem). Diferente de «Por WhatsApp», que só abre a conversa no celular de quem vende.

type Resultado = { bloqueada: boolean; aviso: string; mensagem: { estado: string } };

export function EnviarWhatsApp({ aberto, onFechar, etapa, id, clienteNome, numero }: { aberto: boolean; onFechar: () => void; etapa: Etapa; id: string; clienteNome?: string; numero?: string }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [para, setPara] = useState("");
  const [consent, setConsent] = useState(false);
  const [texto, setTexto] = useState("");
  const [aviso, setAviso] = useState("");
  const intencao = useIntencao();
  const [modeloDoc, setModeloDoc] = useState<EscolhaModeloOficial | null>(null);
  const plural = etapa === "orcamento" ? "/orcamentos" : "/vendas";
  const modeloInvalido = modeloDoc !== null && !modeloDoc.valido;

  const { executar: enviar, ocupado: enviando } = useAcaoUnica(async () => {
    setAviso("");
    try {
      const corpo = {
        para: para.trim() || undefined,
        texto: modeloDoc ? undefined : texto.trim() || undefined,
        consentimento_confirmado: consent || undefined,
        ...(modeloDoc ? { modelo_oficial: modeloDoc.nome, modelo_idioma: modeloDoc.idioma, modelo_variaveis: modeloDoc.variaveis } : {}),
      };
      // a mesma intenção repete a chave: reenviar depois de uma resposta perdida não manda (nem paga) o modelo duas vezes
      const r = (await intencao(corpo, (chave) =>
        api.call(api.client.POST(`${plural}/{id}/enviar-whatsapp` as "/vendas/{id}/enviar-whatsapp", { params: { path: { id } }, body: { ...corpo, chave } })),
      )) as Resultado;
      qc.invalidateQueries({ queryKey: ["pedido-envios", id] });
      if (r.bloqueada) {
        setAviso(r.aviso);
        return;
      }
      toast("PDF na fila de envio do WhatsApp.");
      onFechar();
    } catch (e) {
      toast(msgErro(e, "Não foi possível enviar."), "erro");
    }
  });

  return (
    <Modal
      open={aberto}
      onClose={onFechar}
      title="Enviar o PDF por WhatsApp"
      footer={
        <>
          <button className="btn ghost" onClick={onFechar}>Cancelar</button>
          <button className="btn primary" onClick={() => void enviar()} disabled={enviando || modeloInvalido} aria-busy={enviando} data-testid="zap-enviar">{enviando ? "Enviando…" : "Enviar"}</button>
        </>
      }
    >
      <div className="zap-form" data-testid="zap-modal">
        <Field label="Telefone do cliente" hint="Com DDD. Vazio envia ao celular do cadastro do cliente.">
          <Input kind="telefone" value={para} onChange={(e) => setPara(e.target.value)} aria-label="Telefone do cliente" />
        </Field>
        <SeletorModeloDocumento
          ativo={aberto}
          sugestoes={[clienteNome ?? "", numero ?? ""]}
          onChange={setModeloDoc}
        />
        {!modeloDoc && (
          <Field label="Mensagem" hint="Vazio usa o modelo da empresa (Configurações › Canais de mensagem). Aceita {cliente}, {numero}, {total}.">
            <textarea rows={3} maxLength={1500} value={texto} onChange={(e) => setTexto(e.target.value)} aria-label="Mensagem" />
          </Field>
        )}
        <label className="zap-consent">
          <input type="checkbox" checked={consent} onChange={(e) => setConsent(e.target.checked)} data-testid="zap-consentimento" />
          <span>O cliente concordou em receber mensagens por WhatsApp. Fica registrado quem confirmou e quando.</span>
        </label>
        {aviso && <p className="zap-nota" role="status" data-testid="zap-aviso">{aviso}</p>}
      </div>
    </Modal>
  );
}
