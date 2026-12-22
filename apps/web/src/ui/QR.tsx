import qrcode from "qrcode-generator";
import { useMemo } from "react";

/** QR Code (imagem) de um texto: link da proposta, "Pix copia e cola"… */
export function QR({ texto, tamanho = 180, alt = "QR code do link" }: { texto: string; tamanho?: number; alt?: string }) {
  const src = useMemo(() => {
    const q = qrcode(0, "M");
    q.addData(texto);
    q.make();
    return q.createDataURL(6, 2);
  }, [texto]);
  return <img src={src} width={tamanho} height={tamanho} alt={alt} />;
}
