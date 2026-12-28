// conversas-57: o arquivo que o cliente mandou (foto, áudio ou documento), dentro da bolha da conversa. O arquivo vem pela rota da
// conversa, com login; nada é aberto direto de um endereço público. CONV-57a: o espaço dos números sem cadastro, na lista.
import { DownloadSimple, FileText, ListChecks, Play, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { useImagemProtegida, useUrlLocal } from "../lib/imagem";
import { ehStatus, msgErro } from "../lib/erro";
import { tamanhoArquivo } from "../lib/numeros";
import { useQuandoPerto } from "../lib/quando-perto";
import { api, useCan } from "../lib/session";
import { ErroCarregar, opcoesFalharam } from "../ui/ErroCarregar";
import { Field, Modal, Select, useConfirm, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { useBaixarArquivo } from "../ui/useBaixarArquivo";

export type ArquivoConversa = Schemas["ArquivoMensagem"];

const AVISO: Record<string, string> = {
  baixando: "Baixando o arquivo…",
  aguardando: "Ainda não foi possível baixar. O sistema tenta novamente de forma automática.",
  grande: "Arquivo não salvo: excede 16 MB.",
  tipo: "Arquivo não salvo: este tipo não é aceito.",
  cota: "Arquivo não salvo: o espaço dos arquivos das conversas está esgotado.",
  limite: "Arquivo não salvo: este número excedeu o limite diário de arquivos.",
  falhou: "Não foi possível baixar o arquivo, e o link do WhatsApp expirou. Solicite ao cliente um novo envio.",
  apagada: "Arquivo excluído.",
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

const CHAVE_ESPACO = ["conversas-espaco"];
const quantos = (n: number) => `${n} ${n === 1 ? "arquivo" : "arquivos"}`;
const idade = (dias: number) => (dias === 0 ? "Todos" : `Recebidos há mais de ${dias} dias`);
type Espaco = Schemas["EspacoSemCadastro"];

/** Quanto os números sem cadastro ocupam e o apagar em lote dos antigos (só quem responde; nada é apagado sozinho). */
export function EspacoSemCadastro() {
  const toast = useToast();
  const qc = useQueryClient();
  // o que a confirmação mostra: a foto tirada ao abrir, para apagar exatamente o que a pessoa leu
  const [aberto, setAberto] = useState<Espaco | null>(null);
  const [dias, setDias] = useState(0);
  // a conta lê todos os arquivos: sem atualização periódica; vale a de ao abrir a tela, a confirmação refaz
  const espaco = useQuery({ queryKey: CHAVE_ESPACO, queryFn: () => api.call(api.client.GET("/conversas/espaco-sem-cadastro")), staleTime: 5 * 60_000, refetchOnWindowFocus: false });
  const faixas = (aberto?.faixas ?? []).filter((f) => f.arquivos > 0);
  const faixa = faixas.find((f) => f.dias === dias) ?? faixas[0];
  async function mostrar() {
    const { data, error } = await espaco.refetch();
    if (!data) return toast(msgErro(error, "Não foi possível consultar o espaço dos arquivos."), "erro");
    setDias((data.faixas ?? []).find((f) => f.arquivos > 0)?.dias ?? 0); // começa pelos mais antigos
    setAberto(data);
  }
  const { executar: apagar, ocupado: apagando } = useAcaoUnica(async () => {
    if (!faixa || !aberto) return;
    const { antes_de, selo, arquivos, tamanho } = faixa; // só o conjunto que a pessoa leu
    try {
      const r = await api.call(api.client.POST("/conversas/espaco-sem-cadastro/apagar", { body: { antes_de, contado_em: aberto.contado_em, selo, arquivos, tamanho } }));
      await Promise.all([qc.invalidateQueries({ queryKey: CHAVE_ESPACO }), qc.invalidateQueries({ queryKey: ["conversa"] })]);
      toast(`${quantos(r.arquivos)} excluído${r.arquivos === 1 ? "" : "s"} (${tamanhoArquivo(r.bytes)}).`);
      setAberto(null);
    } catch (e) {
      toast(msgErro(e, "Não foi possível excluir os arquivos."), "erro");
      if (ehStatus(e, 409)) await mostrar(); // o conjunto mudou: mostra os números novos para confirmar de novo
    }
  });
  if (opcoesFalharam(espaco)) return <ErroCarregar q={espaco} compacto titulo="Não foi possível consultar o espaço dos arquivos de números sem cadastro" />;
  const d = espaco.data;
  if (!d || d.arquivos === 0) return null;
  return (
    <div className={`cv-espaco${d.bytes >= d.cota * 0.8 ? " cheio" : ""}`} data-testid="conversa-espaco">
      <span>Arquivos de números sem cadastro: <b>{tamanhoArquivo(d.bytes)}</b> <span className="cv-junto">de {tamanhoArquivo(d.cota)}</span></span>
      <button type="button" className="btn sm ghost" onClick={() => void mostrar()} data-testid="conversa-espaco-liberar"><Trash size={15} /> Liberar espaço</button>
      <Modal
        open={!!aberto}
        onClose={() => setAberto(null)}
        title="Liberar espaço"
        footer={
          <>
            <button type="button" className="btn ghost" onClick={() => setAberto(null)}>Cancelar</button>
            {faixa && (
              <button type="button" className="btn danger" onClick={() => void apagar()} disabled={apagando} aria-busy={apagando} data-testid="conversa-espaco-apagar">
                Excluir {quantos(faixa.arquivos)}
              </button>
            )}
          </>
        }
      >
        {faixa ? (
          <div className="cv-espaco-modal">
            <Field label="Arquivos a excluir">
              <Select value={String(faixa.dias)} onChange={(e) => setDias(Number(e.target.value))} options={faixas.map((f) => ({ value: String(f.dias), label: `${idade(f.dias)} (${quantos(f.arquivos)}, ${tamanhoArquivo(f.bytes)})` }))} data-testid="conversa-espaco-idade" />
            </Field>
            <p data-testid="conversa-espaco-resumo">
              {quantos(faixa.arquivos)} ({tamanhoArquivo(faixa.bytes)}) de números sem cadastro {faixa.arquivos === 1 ? "será excluído" : "serão excluídos"} definitivamente do sistema. O texto das conversas é mantido.
            </p>
          </div>
        ) : (
          <p className="cv-espaco-modal">Não há arquivos para excluir.</p>
        )}
      </Modal>
    </div>
  );
}

export function ArquivoDaBolha({ conversa, mensagem, arquivo, entrada, onLer }: { conversa: string; mensagem: string; arquivo: ArquivoConversa; entrada: boolean; onLer: () => void }) {
  const { baixar, baixando } = useBaixarArquivo();
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node: confirmacao } = useConfirm();
  const { executar: apagar, ocupado: apagando } = useAcaoUnica(async () => {
    if (!(await confirm("Excluir o arquivo", "O arquivo é excluído definitivamente do sistema. A mensagem permanece na conversa.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/conversas/{id}/mensagens/{msg}/arquivo", { params: { path: { id: conversa, msg: mensagem } } }));
      await Promise.all([qc.invalidateQueries({ queryKey: ["conversa", conversa] }), qc.invalidateQueries({ queryKey: CHAVE_ESPACO })]);
      toast("Arquivo excluído.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível excluir o arquivo."), "erro");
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
        {can("conversas.responder") && <button type="button" className="btn sm ghost" disabled={apagando} onClick={() => void apagar()} data-testid="conversa-apagar-arquivo"><Trash size={15} /> Excluir</button>}
      </div>
      {criaPedido && arquivo.leitura === "grande" && <p className="cv-arq-aviso" data-testid="conversa-ler-grande">Arquivo grande demais para «Ler pedido» (foto, PDF e planilha até 10 MB; áudio até 4 MB).</p>}
      {confirmacao}
    </div>
  );
}
