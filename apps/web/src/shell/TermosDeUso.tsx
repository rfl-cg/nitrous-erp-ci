import { FileText } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../lib/erro";
import { FUSO_BRASILIA, fmtData } from "../lib/datas";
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
  // a versão cujo texto a pessoa abriu ("" = janela fechada): versão trocada com a janela aberta não se aceita sem abrir o texto novo
  const [lida, setLida] = useState("");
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
      setLida("");
      qc.setQueryData(CHAVE, {});
      toast("Aceite dos termos registrado.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível registrar o aceite."));
      await qc.invalidateQueries({ queryKey: CHAVE }); // versão trocada: o texto atual aparece na mesma janela
    }
  });
  if (!termo && !lida) return null;
  const aberto = lida !== "";
  const fechar = () => setLida("");
  const abrir = (id: string) => {
    setErro("");
    setLida(id);
  };
  const trocou = !!termo && aberto && termo.id !== lida;
  return (
    <>
      {termo && (
        <div className="avp-lista">
          <div className="avp" role="status" data-testid="aviso-termos">
            <FileText className="ic" aria-hidden />
            <div className="avp-txt"><b>Termos de uso pendentes de aceite.</b> <span>{termo.titulo}</span></div>
            <button type="button" className="btn" onClick={() => abrir(termo.id)}>Ler os termos</button>
          </div>
        </div>
      )}
      <Modal open={aberto} onClose={fechar} title="Termos de uso" wide footer={
        !termo ? <button type="button" className="btn primary" onClick={fechar}>Fechar</button> : (
          <>
            <button type="button" className="btn" onClick={fechar}>Ler depois</button>
            <Button className="primary" carregando={ocupado} disabled={trocou} onClick={() => void aceitar()}>Aceitar os termos</Button>
          </>
        )
      }>
        {!termo ? (
          <p role="status">A versão apresentada foi retirada. Não há termos pendentes de aceite.</p>
        ) : trocou ? (
          <div role="status">
            <p>Os termos foram atualizados. Abra o texto atual antes de aceitar.</p>
            <button type="button" className="btn" onClick={() => abrir(termo.id)}>Abrir o texto atual</button>
          </div>
        ) : (
          <>
            <h3 className="avp-titulo">{termo.titulo}</h3>
            <p className="avp-versao">Versão {termo.versao}, publicada em {fmtData(termo.publicado_em, FUSO_BRASILIA)}</p>
            <div className="avp-documento">{termo.texto}</div>
          </>
        )}
        {erro && !trocou && <p className="avp-erro" role="alert">{erro}</p>}
      </Modal>
    </>
  );
}
