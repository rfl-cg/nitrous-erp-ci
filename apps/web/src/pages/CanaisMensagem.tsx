import { msgErro } from "../lib/erro";
import "./canais-mensagem.css";
import { ArrowClockwise } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, useCan } from "../lib/session";
import { TabelaResponsiva } from "../ui/ListaCartoes";
import { Empty, Field, Input, Select, Spinner, Switch, useToast, ThAcoes } from "../ui/ui";
import { ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { AtendimentoIA } from "./AtendimentoIA";
import { ConexaoWhatsApp, ModelosMensagem, RegrasEnvio, UsoWhatsAppOficial, type RegrasCanal } from "./CanaisMensagemExtras";
import { Head } from "./Configuracoes";
import { diaHoraBR as quando } from "../lib/format";
import { TelegramEmpresa } from "./TelegramEmpresa";
import { GuardaDaSecao, useMarcarSujo, usePerguntaNoCelular } from "./secoesNoCelular";

// V-04 (base): canais de mensagem (WhatsApp para clientes, Telegram para a equipe) e a fila de saída.
// CH: o WhatsApp da empresa sai pela Evolution API (conexão por QR code, regras e modelos em CanaisMensagemExtras); sem provedor o canal
// fica desligado, «em breve».

type Canal = {
  id: string | null;
  tipo: "whatsapp" | "telegram";
  provedor: string;
  ativo: boolean;
  remetente: string;
  tem_credenciais: boolean;
  limite_por_minuto: number;
  silencio_inicio: string;
  silencio_fim: string;
  limite_por_dia: number;
  limite_por_contato_dia: number;
  cobranca_ativa: boolean;
  tem_instancia: boolean;
  provedores_disponiveis: string[];
  atualizado_em: string | null;
};
type Mensagem = {
  id: string;
  canal: "whatsapp" | "telegram";
  finalidade: "cliente" | "equipe";
  tipo: string;
  destino: string;
  estado: Estado;
  tentativas: number;
  erro: string;
  origem: string;
  proxima_em?: string | null;
  criado_em: string;
  enviado_em?: string | null;
};
type Estado = "pendente" | "em_andamento" | "enviada" | "entregue" | "lida" | "morta" | "bloqueada";
type Fila = { items: Mensagem[]; total: number; page: number; per_page: number; resumo: Record<string, number> };

const NOME_CANAL: Record<string, { nome: string; para: string }> = {
  whatsapp: { nome: "WhatsApp", para: "Avisos e documentos para os clientes, só para quem deu consentimento." },
  telegram: { nome: "Telegram", para: "Avisos e consultas para a equipe." },
};
const NOME_PROVEDOR: Record<string, string> = { fake: "Provedor de teste (não envia mensagens reais)", whatsmeow: "WhatsApp (whatsmeow)", evolution: "WhatsApp (Evolution API)", telegram_bot: "Bot do Telegram", meta_cloud: "WhatsApp oficial (Meta)" };
const ESTADOS: Record<Estado, { texto: string; classe: string }> = {
  pendente: { texto: "Na fila", classe: "s-wait" },
  em_andamento: { texto: "Enviando", classe: "s-wait" },
  enviada: { texto: "Enviada", classe: "s-ok" },
  entregue: { texto: "Entregue", classe: "s-ok" },
  lida: { texto: "Lida", classe: "s-ok" },
  morta: { texto: "Falhou", classe: "s-cancel" },
  bloqueada: { texto: "Bloqueada", classe: "s-draft" },
};

/** O cartão de um canal (ligar, provedor, número). Também usado em «Configurar o Nitrous» (ONB-03). */
export function CartaoCanal({ canal, podeEditar }: { canal: Canal; podeEditar: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const disponivel = canal.provedores_disponiveis.length > 0;
  const [provedor, setProvedor] = useState(canal.provedor || canal.provedores_disponiveis[0] || "");
  const [remetente, setRemetente] = useState(canal.remetente);
  const [salvando, setSalvando] = useState(false);
  const info = NOME_CANAL[canal.tipo];
  useMarcarSujo(podeEditar && (provedor !== (canal.provedor || canal.provedores_disponiveis[0] || "") || remetente.trim() !== canal.remetente));

  async function salvar(ativo: boolean, regras?: Partial<RegrasCanal>) {
    setSalvando(true);
    try {
      await api.call(
        api.client.PUT("/canais-mensagem/{tipo}", {
          params: { path: { tipo: canal.tipo }, query: { versao: canal.atualizado_em ?? undefined } },
          body: { provedor: provedor as "fake", ativo, remetente, limite_por_minuto: canal.limite_por_minuto, ...(regras ? { silencio_inicio: regras.silencio_inicio, silencio_fim: regras.silencio_fim, limite_por_dia: regras.limite_por_dia, limite_por_contato_dia: regras.limite_por_contato_dia, cobranca_ativa: regras.cobranca_ativa } : {}) },
        }),
      );
      await qc.invalidateQueries({ queryKey: ["canais-mensagem"] });
      toast(ativo && !regras ? "Canal ativado." : "Canal salvo."); // salvar só as regras de um canal já ligado não é «ligar»
    } catch (e) {
      toast(msgErro(e, "Não foi possível salvar o canal."));
    } finally {
      setSalvando(false);
    }
  }

  return (
    <section className="cm-canal" data-testid={`canal-${canal.tipo}`} data-ativo={canal.ativo ? "1" : "0"}>
      <header>
        <h2>{info.nome}</h2>
        {canal.ativo ? <span className="status s-ok">Ativado</span> : disponivel ? <span className="status s-draft">Desativado</span> : <span className="status s-draft" data-testid="canal-embreve">Em breve</span>}
      </header>
      <p className="muted">{info.para}</p>
      {!disponivel && <p className="cm-nota">Nenhum provedor de envio está disponível ainda. O canal é ativado quando o provedor estiver disponível.</p>}
      {disponivel && (
        <div className="cm-form">
          <Field label="Provedor">
            <Select value={provedor} onChange={(e) => setProvedor(e.target.value)} disabled={!podeEditar} options={canal.provedores_disponiveis.map((p) => ({ value: p, label: NOME_PROVEDOR[p] ?? p }))} aria-label={`Provedor do ${info.nome}`} />
          </Field>
          <Field label="Remetente" hint="Número ou identificador de quem envia.">
            <Input value={remetente} maxLength={120} onChange={(e) => setRemetente(e.target.value)} disabled={!podeEditar} aria-label={`Remetente do ${info.nome}`} />
          </Field>
          <label className="cm-ativo">
            <span>Ativado</span>
            <Switch checked={canal.ativo} onChange={(v) => podeEditar && !salvando && salvar(v)} label={`${info.nome} ativado`} />
          </label>
          {podeEditar && (
            <button className="btn" onClick={() => salvar(canal.ativo)} disabled={salvando}>Salvar</button>
          )}
        </div>
      )}
      {disponivel && canal.tipo === "whatsapp" && canal.id && (
        <>
          <ConexaoWhatsApp podeEditar={podeEditar} />
          <RegrasEnvio key={canal.atualizado_em} regras={canal} podeEditar={podeEditar} salvando={salvando} salvar={(r) => salvar(canal.ativo, r)} />
        </>
      )}
    </section>
  );
}

export function CanaisMensagem() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const [estado, setEstado] = useState("");
  const envio = usePerguntaNoCelular();
  const canais = useQuery({ queryKey: ["canais-mensagem"], queryFn: () => api.call(api.client.GET("/canais-mensagem")) as Promise<Canal[]> });
  const fila = useQuery({
    queryKey: ["canais-mensagem-fila", estado],
    queryFn: () => api.call(api.client.GET("/canais-mensagem/fila", { params: { query: { estado: (estado || undefined) as Estado | undefined, per_page: 50 } } })) as Promise<Fila>,
    refetchInterval: 10_000,
  });

  async function reenviar(m: Mensagem) {
    if (!(await envio.perguntar("Reenviar a mensagem?", `Ela volta à fila de envio para ${m.destino}.`, "Reenviar"))) return;
    try {
      await api.call(api.client.POST("/canais-mensagem/fila/{id}/reenviar", { params: { path: { id: m.id } } }));
      await qc.invalidateQueries({ queryKey: ["canais-mensagem-fila"] });
      toast("Mensagem devolvida à fila.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível reenviar."));
    }
  }

  const resumo = fila.data?.resumo ?? {};
  return (
    <GuardaDaSecao>
    <div className="canais-pg" data-testid="canais-mensagem">
      <Head titulo="Canais de mensagem" />
      {envio.node}
      <p className="muted cm-intro">WhatsApp para clientes e Telegram para a equipe. Toda mensagem entra em uma fila, é reenviada com intervalo crescente em caso de falha e só é enviada a clientes que deram consentimento.</p>
      {canais.isPending && <Spinner />}
      {canais.error && <div className="cm-erro" role="alert">Não foi possível carregar os canais.</div>}
      <div className="cm-canais">
        {(canais.data ?? []).map((c) =>
          c.tipo === "telegram" ? (
            <TelegramEmpresa key="telegram" podeEditar={can("config.canais")} />
          ) : (
            <CartaoCanal key={`${c.tipo}-${c.atualizado_em}`} canal={c} podeEditar={can("config.canais")} />
          ),
        )}
      </div>

      {can("config.canais") && <AtendimentoIA />}

      <ModelosMensagem podeEditar={can("config.canais")} />

      <UsoWhatsAppOficial podeVer={can("config.canais") || can("config.canais.ver")} />

      <h2 className="cm-titulo">Fila de envio</h2>
      <div className="cm-resumo" data-testid="fila-resumo">
        {(["pendente", "enviada", "entregue", "morta", "bloqueada"] as Estado[]).map((e) => (
          <span key={e} className="cm-chip">
            {ESTADOS[e].texto}: <b>{resumo[e] ?? 0}</b>
          </span>
        ))}
      </div>
      <div className="cm-filtros">
        <Select value={estado} onChange={(e) => setEstado(e.target.value)} placeholder="Todos os estados" options={(Object.keys(ESTADOS) as Estado[]).map((e) => ({ value: e, label: ESTADOS[e].texto }))} aria-label="Filtrar por estado" />
      </div>
      {fila.isPending && <Spinner />}
      {/* UX-26: sem isto a fila de envio sumia calada, sem o vazio nem as mensagens */}
      {estadoDaLista(fila, false) === "erro" && <ErroCarregar q={fila} oque="a fila de envio" />}
      {fila.data && fila.data.items.length === 0 && <Empty title="Nenhuma mensagem na fila" text="Quando uma automação (como o aviso da situação do pedido) enviar uma mensagem, ela aparece aqui." />}
      {fila.data && fila.data.items.length > 0 && (
        <TabelaResponsiva rotulo="Fila de envio" className="table-wrap reveal" colunas={[{ id: "0", label: "Data e hora", prioridade: 1, principal: true }, { id: "1", label: "Canal", prioridade: 2 }, { id: "2", label: "Destino", prioridade: 2 }, { id: "3", label: "Origem", prioridade: 3 }, { id: "4", label: "Estado", prioridade: 1 }, { id: "5", label: "Tentativas", prioridade: 3 }, { id: "6", label: "", prioridade: 1 }]}>
          <table>
            <thead>
              <tr>
                <th>Data e hora</th>
                <th>Canal</th>
                <th>Destino</th>
                <th>Origem</th>
                <th>Estado</th>
                <th className="r">Tentativas</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {fila.data.items.map((m) => (
                <tr key={m.id} data-testid="fila-linha" data-estado={m.estado}>
                  <td>{quando(m.criado_em)}</td>
                  <td>{NOME_CANAL[m.canal]?.nome}</td>
                  <td className="mono">{m.destino}</td>
                  <td>{m.origem || "—"}</td>
                  <td>
                    <span className={`status ${ESTADOS[m.estado].classe}`}>{ESTADOS[m.estado].texto}</span>
                    {m.erro && <div className="cm-motivo">{m.erro}</div>}
                  </td>
                  <td className="r num">{m.tentativas}</td>
                  <td className="r">
                    {can("config.canais") && (m.estado === "morta" || m.estado === "bloqueada") && (
                      <button className="btn sm" onClick={() => reenviar(m)} aria-label="Reenviar mensagem">
                        <ArrowClockwise size={14} /> Reenviar
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
    </div>
    </GuardaDaSecao>
  );
}
