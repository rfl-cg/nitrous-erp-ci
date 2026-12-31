import { msgErroSimples } from "../../lib/erro";
import { useState } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { useSaidaDaFolha } from "./folha";
import { api } from "../../lib/session";
import { emailValido, extrairEmail } from "../../lib/validacao";
import { Field, Input, Modal, useToast } from "../../ui/ui";
import { MODELO, type Modelo } from "./comum";

const erroDe = msgErroSimples;
const MOTIVO_EMAIL = "Digite só o endereço, como nome@empresa.com.br";

/** Envia o link do DANFE e o XML por e-mail. Com `servico`, é a NFS-e (mesmo modal; muda a rota, o nome e o texto do anexo). */
export function EmailModal({ modelo = 55, servico, nota, padrao, onClose, onFeito }: { modelo?: Modelo; servico?: boolean; nota: { id: string; numero: number } | null; padrao?: string; onClose: () => void; onFeito: () => void }) {
  const M = servico ? { nome: "NFS-e", api: "/fiscal/nfse" } : MODELO[modelo];
  const toast = useToast();
  const k = `email:${servico ? "nfse" : modelo}:${nota?.id}:`;
  const [para, setPara] = useEstadoDaTela<string | null>(`${k}para`, null);
  const [msg, setMsg] = useEstadoDaTela(`${k}msg`, "");
  const [xml, setXml] = useEstadoDaTela(`${k}xml`, true);
  const [pdf, setPdf] = useEstadoDaTela(`${k}pdf`, true);
  const [erro, setErro] = useState("");
  const fechar = () => {
    setPara(null);
    setMsg("");
    setXml(true);
    setPdf(true);
    setErro("");
    onClose();
  };
  const { executar: enviar, ocupado: enviando } = useAcaoUnicaDaTela(`${k}envio`, async () => {
    if (!nota) return;
    setErro("");
    try {
      const e = await api.call(api.client.POST(`${M.api}/{id}/email` as "/fiscal/nfe/{id}/email", { params: { path: { id: nota.id } }, body: { para: (para ?? extrairEmail(padrao)).trim(), mensagem: msg || undefined, anexar_xml: xml, anexar_pdf: pdf } }));
      toast(e.status === "enviado" ? `E-mail enviado para ${e.destino}` : `O e-mail não foi enviado: ${e.erro}`, e.status === "enviado" ? undefined : "erro");
      onFeito();
      if (e.status === "enviado") fechar();
    } catch (e) {
      setErro(erroDe(e, "Não foi possível enviar o e-mail agora."));
    }
  });
  // O e-mail gravado no cadastro pode ter o nome na frente («Fulano <a@b.com>»); a pessoa vê só o endereço. O que ela digita segue exigindo o endereço limpo.
  const valor = para ?? extrairEmail(padrao);
  const invalido = valor.trim() !== "" && !emailValido(valor);
  const saida = useSaidaDaFolha(para !== null || !!msg.trim(), fechar);
  return (
    <>
    <Modal
      open={!!nota}
      onClose={saida.fechar}
      title={nota ? `Enviar a ${M.nome} nº ${nota.numero} por e-mail` : ""}
      footer={
        <>
          <button className="btn ghost" onClick={saida.fechar}>
            Voltar
          </button>
          <button className="btn primary" onClick={() => void enviar()} disabled={enviando || !emailValido(valor)} data-testid="enviar-email-nota">
            {enviando ? "Enviando…" : "Enviar"}
          </button>
        </>
      }
    >
      <Field label="Para" req error={erro || (invalido ? MOTIVO_EMAIL : "")} errorId="email-para-motivo">
        <Input kind="email" type="email" value={valor} onChange={(e) => setPara(e.target.value)} aria-label="E-mail do destinatário" data-testid="email-para" />
      </Field>
      <Field label="Mensagem" hint={servico ? "O link da consulta pública é acrescentado ao texto." : "O link do DANFE é acrescentado ao texto."}>
        <textarea rows={3} value={msg} onChange={(e) => setMsg(e.target.value)} aria-label="Mensagem" />
      </Field>
      <label className="fis-email-anexo">
        <input type="checkbox" checked={xml} onChange={(e) => setXml(e.target.checked)} /> Anexar o XML da nota
      </label>
      <label className="fis-email-anexo">
        <input type="checkbox" checked={pdf} onChange={(e) => setPdf(e.target.checked)} /> Anexar o PDF do {servico ? "DANFSe" : "DANFE"}
      </label>
      {saida.marca}
    </Modal>
    {saida.node}
    </>
  );
}
