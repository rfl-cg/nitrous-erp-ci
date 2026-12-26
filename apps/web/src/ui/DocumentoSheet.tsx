import { useEffect, useState } from "react";
import { Sheet } from "./Sheet";
import { compartilhar, baixarArquivo } from "../lib/format";
import { copiarTexto } from "../lib/copiar";
import type { AcaoDocumento } from "../lib/documentos";
import { linkWhatsApp } from "../lib/whatsapp";

export function DocumentoSheet() {
  const [acao, setAcao] = useState<AcaoDocumento>();
  const [aviso, setAviso] = useState("");
  useEffect(() => {
    const abrir = (e: Event) => {
      setAviso("");
      const nova = (e as CustomEvent<AcaoDocumento>).detail;
      // O lote fiscal entrega os XML em chamadas sucessivas: preserve todos até fechar.
      setAcao(anterior => ({
        ...nova,
        arquivos: nova.arquivo ? [...(anterior?.arquivos ?? []), nova.arquivo] : nova.arquivos,
      }));
    };
    window.addEventListener("documento-acoes", abrir);
    return () => window.removeEventListener("documento-acoes", abrir);
  }, []);
  const texto = acao?.texto;
  const fechar = () => { setAcao(undefined); acao?.aoFechar?.(); };
  return <Sheet open={!!acao} title="Imprimir e compartilhar" onClose={fechar}>
    <div className="documento-acoes">
      {acao?.imprimir && <button className="btn primary" onClick={() => { const executar = acao.imprimir!; executar(); fechar(); }}>Imprimir / salvar PDF</button>}
      {(texto || acao?.arquivos?.length) && <button className="btn" onClick={async () => {
        try { setAviso(await compartilhar({ text: texto, files: acao?.arquivos })); }
        catch { setAviso("Não foi possível compartilhar. Tente novamente."); }
      }}>Compartilhar</button>}
      {acao?.arquivos?.map((arquivo, i) => <button key={i} className="btn" onClick={() => baixarArquivo(arquivo, arquivo.name)}>Baixar {acao.arquivos!.length > 1 ? arquivo.name : "arquivo"}</button>)}
      {texto && <>
        <button className="btn" onClick={async () => setAviso((await copiarTexto(texto)) ? "Link ou texto copiado." : "Copie o texto abaixo.")}>Copiar link ou texto</button>
        <a className="btn" href={acao?.whatsapp ?? linkWhatsApp(undefined, texto)} target="_blank" rel="noopener noreferrer">WhatsApp</a>
        <a className="btn" href={`mailto:?body=${encodeURIComponent(texto)}`}>E-mail</a>
        <textarea aria-label="Texto para compartilhar" readOnly value={texto} />
      </>}
      {aviso && <p role="status">{aviso}</p>}
    </div>
  </Sheet>;
}
