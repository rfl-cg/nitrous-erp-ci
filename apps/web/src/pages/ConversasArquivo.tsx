// conversas-57: o arquivo que o cliente mandou (foto, áudio ou documento), dentro da bolha da conversa. O arquivo vem pela rota da
// conversa, com login; nada é aberto direto de um endereço público.
import { DownloadSimple, FileText, ListChecks, Play, Trash } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { useImagemProtegida, useUrlLocal } from "../lib/imagem";
import { msgErro } from "../lib/erro";
import { tamanhoArquivo } from "../lib/numeros";
import { useQuandoPerto } from "../lib/quando-perto";
import { api, useCan } from "../lib/session";
import { useConfirm, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { useBaixarArquivo } from "../ui/useBaixarArquivo";

export type ArquivoConversa = Schemas["ArquivoMensagem"];

const AVISO: Record<string, string> = {
  baixando: "Baixando o arquivo…",
  aguardando: "Ainda não foi possível baixar. O sistema tenta de novo sozinho.",
  grande: "Arquivo não guardado: passa de 16 MB.",
  tipo: "Arquivo não guardado: este tipo não é aceito.",
  cota: "Arquivo não guardado: o espaço dos arquivos das conversas está cheio.",
  limite: "Arquivo não guardado: este número passou do limite de arquivos do dia.",
  falhou: "Não foi possível baixar o arquivo, e o link do WhatsApp venceu. Peça ao cliente para enviar de novo.",
  apagada: "Arquivo apagado.",
};

/** Diz se dá para ler um pedido do arquivo (o servidor decide pelo tipo e pelo tamanho) e se a leitura gasta IA (planilha não gasta). */
export const leituraDe = (a: ArquivoConversa) => (a.estado === "guardada" && (a.leitura === "ia" || a.leitura === "planilha") ? { usaIA: a.leitura === "ia" } : null);

export const rotaDoArquivo = (conversa: string, mensagem: string) => `/conversas/${conversa}/mensagens/${mensagem}/arquivo`;

/** Baixa o arquivo como Blob já com o tipo que o servidor conferiu (o download vem como «octet-stream» quando não abre no navegador). */
export async function baixarDaConversa(conversa: string, mensagem: string, mime: string): Promise<Blob> {
  const { blob } = await api.download(rotaDoArquivo(conversa, mensagem)); // baixar:ok o conteúdo vai para o leitor de pedido ou o tocador, não para o disco
  return new Blob([blob], { type: mime });
}

function Imagem({ origem, nome }: { origem: string; nome: string }) {
  const caixa = useRef<HTMLDivElement>(null);
  const visivel = useQuandoPerto(caixa, "240px"); // só baixa a foto que chegou perto da tela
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

export function ArquivoDaBolha({ conversa, mensagem, arquivo, entrada, onLer }: { conversa: string; mensagem: string; arquivo: ArquivoConversa; entrada: boolean; onLer: () => void }) {
  const { baixar, baixando } = useBaixarArquivo();
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node: confirmacao } = useConfirm();
  const { executar: apagar, ocupado: apagando } = useAcaoUnica(async () => {
    if (!(await confirm("Apagar o arquivo", "O arquivo sai de vez do sistema. A mensagem continua na conversa.", "Apagar", true))) return;
    try {
      await api.call(api.client.DELETE("/conversas/{id}/mensagens/{msg}/arquivo", { params: { path: { id: conversa, msg: mensagem } } }));
      await qc.invalidateQueries({ queryKey: ["conversa", conversa] });
      toast("Arquivo apagado.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível apagar o arquivo."), "erro");
    }
  });
  if (arquivo.estado !== "guardada") {
    return <p className="cv-arq-aviso" data-testid="conversa-arquivo" data-estado={arquivo.estado}>{AVISO[arquivo.estado] ?? AVISO.falhou}</p>;
  }
  const foto = arquivo.mime.startsWith("image/");
  const audio = arquivo.mime.startsWith("audio/");
  const criaPedido = entrada && can("vendas.orcamentos.criar");
  const leitura = leituraDe(arquivo);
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
        {criaPedido && leitura && (!leitura.usaIA || can("ia.usar")) && <button type="button" className="btn sm" onClick={onLer} data-testid="conversa-ler-pedido"><ListChecks size={15} /> Ler pedido</button>}
        {can("conversas.responder") && <button type="button" className="btn sm ghost" disabled={apagando} onClick={() => void apagar()} data-testid="conversa-apagar-arquivo"><Trash size={15} /> Apagar</button>}
      </div>
      {criaPedido && arquivo.leitura === "grande" && <p className="cv-arq-aviso" data-testid="conversa-ler-grande">Grande demais para o «Ler pedido» (foto, PDF e planilha até 10 MB; áudio até 4 MB).</p>}
      {confirmacao}
    </div>
  );
}
