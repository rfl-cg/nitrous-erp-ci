import { Camera, X } from "@phosphor-icons/react";
import { useRef } from "react";
import { msgErroLocal } from "../../lib/erro";
import { useToast } from "../../ui/ui";
import { fotoParaJpeg } from "./rota-local";
import "./foto-fachada.css";

/**
 * Foto da fachada: abre a câmera do aparelho (ou a galeria), reduz para o limite do sistema e mostra a prévia com «Remover».
 * Usada no check-in da visita (LX-05) e na assinatura do pedido (LX-11); quem chama põe o título e guarda a imagem.
 */
export function FotoFachada({ foto, onMudar, testid, desabilitado }: { foto: string | null; onMudar: (f: string | null) => void; testid: string; desabilitado?: boolean }) {
  const toast = useToast();
  const arquivo = useRef<HTMLInputElement>(null);
  const tirarFoto = async (f: File | undefined) => {
    if (!f) return;
    try {
      onMudar(await fotoParaJpeg(f));
    } catch (x) {
      toast(msgErroLocal(x, "Não foi possível usar a foto."), "erro");
    }
  };
  return (
    <>
      <input ref={arquivo} type="file" accept="image/*" capture="environment" hidden onChange={(e) => (void tirarFoto(e.target.files?.[0]), (e.target.value = ""))} data-testid={testid} />
      {foto ? (
        <div className="rt-foto">
          <img src={foto} alt="Fachada do cliente" />
          <button type="button" className="rt-foto-x" aria-label="Remover a foto" disabled={desabilitado} onClick={() => onMudar(null)}><X className="ic" /></button>
        </div>
      ) : (
        <button type="button" className="rt-foto-ph" disabled={desabilitado} onClick={() => arquivo.current?.click()}><Camera className="ic" /><span>Tirar foto</span></button>
      )}
    </>
  );
}
