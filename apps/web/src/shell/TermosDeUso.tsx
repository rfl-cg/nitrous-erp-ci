import { FileText } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../lib/erro";
import { FUSO_BRASILIA, fmtDiaHora } from "../lib/datas";
import { api, comRenovacao } from "../lib/session";
import { Button, Modal, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import "./avisos-plataforma.css";

/**
 * CD-46: termos de uso publicados pelo dono da plataforma. Cada usuário lê e aceita a versão vigente; o aviso não trava o uso.
 * Sem versão publicada (ou já aceita) o servidor não devolve nada e nada aparece.
 */
const CHAVE = ["termos-pendentes"];

export default function TermosDeUso() {
  const qc = useQueryClient();
  const toast = useToast();
  const [aberto, setAberto] = useState(false);
  const [erro, setErro] = useState("");
  // erro-silencioso: sem resposta não há termo a apresentar; a consulta repete na próxima abertura e nada depende dela
  const { data } = useQuery({
    queryKey: CHAVE,
    queryFn: () => comRenovacao(() => api.call(api.client.GET("/termos/pendente"))),
    staleTime: 10 * 60_000,
    retry: false,
  });
  const termo = data?.pendente;
  const { executar: aceitar, ocupado } = useAcaoUnica(async () => {
    if (!termo) return;
    setErro("");
    try {
      await api.call(api.client.POST("/termos/{id}/aceitar", { params: { path: { id: termo.id } } }));
      setAberto(false);
      qc.setQueryData(CHAVE, {});
      toast("Aceite dos termos registrado.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível registrar o aceite."));
      await qc.invalidateQueries({ queryKey: CHAVE }); // versão trocada: o texto atual aparece na mesma janela
    }
  });
  if (!termo) return null;
  return (
    <>
      <div className="avp-lista">
        <div className="avp" role="status" data-testid="aviso-termos">
          <FileText className="ic" aria-hidden />
          <div className="avp-txt"><b>Termos de uso pendentes de aceite.</b> <span>{termo.titulo}</span></div>
          <button type="button" className="btn" onClick={() => { setErro(""); setAberto(true); }}>Ler os termos</button>
        </div>
      </div>
      <Modal open={aberto} onClose={() => setAberto(false)} title="Termos de uso" wide footer={
        <>
          <button type="button" className="btn" onClick={() => setAberto(false)}>Ler depois</button>
          <Button className="primary" carregando={ocupado} onClick={() => void aceitar()}>Aceitar os termos</Button>
        </>
      }>
        <h3 className="avp-titulo">{termo.titulo}</h3>
        <p className="avp-versao">Versão {termo.versao}, publicada em {fmtDiaHora(termo.publicado_em, FUSO_BRASILIA)}</p>
        <div className="avp-documento">{termo.texto}</div>
        {erro && <p className="avp-erro" role="alert">{erro}</p>}
      </Modal>
    </>
  );
}
