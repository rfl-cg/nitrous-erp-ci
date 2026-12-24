// conversas-57: o arquivo que o cliente mandou (foto, áudio ou documento), dentro da bolha da conversa. O arquivo vem pela rota da
// conversa, com login; nada é aberto direto de um endereço público.
import { DownloadSimple, FileText, ListChecks, Play } from "@phosphor-icons/react";
import { useEffect, useRef, useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { useImagemProtegida, useUrlLocal } from "../lib/imagem";
import { msgErro } from "../lib/erro";
import { tamanhoArquivo } from "../lib/numeros";
import { api } from "../lib/session";
import { useToast } from "../ui/ui";
import { useBaixarArquivo } from "../ui/useBaixarArquivo";

export type ArquivoConversa = Schemas["ArquivoMensagem"];

const AVISO: Record<string, string> = {
  baixando: "Baixando o arquivo…",
  grande: "Arquivo não guardado: passa de 16 MB.",
  tipo: "Arquivo não guardado: este tipo não é aceito.",
  cota: "Arquivo não guardado: o espaço dos arquivos das conversas está cheio.",
  falhou: "Não foi possível baixar o arquivo. Peça ao cliente para enviar de novo.",
  apagada: "Arquivo apagado (prazo de guarda ou privacidade).",
};

// os formatos que o «Ler pedido» entende (foto, PDF, áudio e planilha)
const XLSX = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet";
const PLANILHA = [XLSX, "text/csv", "text/plain"];
const LEGIVEIS = ["image/jpeg", "image/png", "image/webp", "application/pdf", "audio/ogg", "audio/mp4", "audio/mpeg", "audio/wav", "audio/webm", ...PLANILHA];
/** Diz se dá para ler um pedido do arquivo e se a leitura gasta IA (planilha não gasta). */
export const leituraDe = (a: ArquivoConversa) => (a.estado === "guardada" && LEGIVEIS.includes(a.mime) ? { usaIA: !PLANILHA.includes(a.mime) } : null);

export const rotaDoArquivo = (conversa: string, mensagem: string) => `/conversas/${conversa}/mensagens/${mensagem}/arquivo`;

/** Baixa o arquivo como Blob já com o tipo que o servidor conferiu (o download vem como «octet-stream» quando não abre no navegador). */
export async function baixarDaConversa(conversa: string, mensagem: string, mime: string): Promise<Blob> {
  const { blob } = await api.download(rotaDoArquivo(conversa, mensagem)); // baixar:ok o conteúdo vai para o leitor de pedido ou o tocador, não para o disco
  return new Blob([blob], { type: mime });
}

function Imagem({ origem, nome }: { origem: string; nome: string }) {
  const caixa = useRef<HTMLDivElement>(null);
  // só baixa a foto que chegou perto da tela
  const [visivel, setVisivel] = useState(typeof IntersectionObserver === "undefined");
  useEffect(() => {
    const el = caixa.current;
    if (!el || visivel) return;
    const o = new IntersectionObserver((e) => e[0]?.isIntersecting && setVisivel(true), { rootMargin: "240px" });
    o.observe(el);
    return () => o.disconnect();
  }, [visivel]);
  const { url, erro } = useImagemProtegida(origem, { ativo: visivel });
  return (
    <div ref={caixa} className="cv-foto">
      {url ? <img src={url} alt={`Foto enviada pelo cliente: ${nome}`} /> : <span className="cv-foto-vazia">{erro ? "Não foi possível abrir a foto." : "Carregando a foto…"}</span>}
    </div>
  );
}

function Audio({ conversa, mensagem, mime }: { conversa: string; mensagem: string; mime: string }) {
  const toast = useToast();
  const [blob, setBlob] = useState<Blob | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const url = useUrlLocal(blob);
  if (url) return <audio className="cv-audio" controls autoPlay src={url} />;
  return (
    <button type="button" className="btn sm" disabled={ocupado} aria-busy={ocupado} onClick={async () => {
      setOcupado(true);
      try { setBlob(await baixarDaConversa(conversa, mensagem, mime)); } catch (e) { toast(msgErro(e, "Não foi possível abrir o áudio."), "erro"); } finally { setOcupado(false); }
    }}>
      <Play size={15} /> Ouvir o áudio
    </button>
  );
}

export function ArquivoDaBolha({ conversa, mensagem, arquivo, podeLer, onLer }: { conversa: string; mensagem: string; arquivo: ArquivoConversa; podeLer: boolean; onLer: () => void }) {
  const { baixar, baixando } = useBaixarArquivo();
  if (arquivo.estado !== "guardada") {
    return <p className="cv-arq-aviso" data-testid="conversa-arquivo" data-estado={arquivo.estado}>{AVISO[arquivo.estado] ?? AVISO.falhou}</p>;
  }
  const foto = arquivo.mime.startsWith("image/");
  const audio = arquivo.mime.startsWith("audio/");
  return (
    <div className="cv-arq" data-testid="conversa-arquivo" data-estado="guardada">
      {foto && <Imagem origem={rotaDoArquivo(conversa, mensagem)} nome={arquivo.nome} />}
      {audio && <Audio conversa={conversa} mensagem={mensagem} mime={arquivo.mime} />}
      <div className="cv-arq-linha">
        {!foto && !audio && <FileText size={18} />}
        <span className="cv-arq-nome">{arquivo.nome} <small>{tamanhoArquivo(arquivo.tamanho)}</small></span>
      </div>
      <div className="cv-arq-acoes">
        <button type="button" className="btn sm ghost" disabled={baixando} onClick={() => void baixar(rotaDoArquivo(conversa, mensagem), { nomePadrao: arquivo.nome, falha: "Não foi possível baixar o arquivo." })} data-testid="conversa-baixar"><DownloadSimple size={15} /> Baixar</button>
        {podeLer && <button type="button" className="btn sm" onClick={onLer} data-testid="conversa-ler-pedido"><ListChecks size={15} /> Ler pedido</button>}
      </div>
    </div>
  );
}
