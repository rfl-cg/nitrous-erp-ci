import { Fingerprint } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { ROTULOS_ACESSO, ROTULOS_DOMINIO_TRILHA, ROTULOS_SEGURANCA, ROTULO_ACAO_DESCONHECIDA } from "../lib/auditoria-rotulos";
import { fmtDataHoraAno2, hojeISO, somaDias } from "../lib/datas";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { ErroCarregar } from "../ui/ErroCarregar";
import { TabelaResponsiva, type ColunaResponsiva } from "../ui/ListaCartoes";
import { BotoesPagina } from "../ui/Paginacao";
import { Empty, Field, Input, InputInteiro, Select, Spinner, useToast } from "../ui/ui";

// PERM-27: a trilha de acesso da empresa (auditoria, config.seguranca) e «meu histórico de acesso» (cada pessoa vê só o seu).
// A trilha guarda só ids, contagens e códigos: nunca o valor lido. O que a tela mostra vem do servidor.

type Item = {
  id: string; seq: number; criado_em: string; evento: string; canal: string; ator_tipo: string; usuario_nome?: string; usuario_id?: string;
  dominio?: string; quantidade?: number; motivo?: string; emergencia: boolean; ip?: string; hash: string;
};
type Pagina = { items: Item[]; total: number; per_page: number };

const EVENTOS: Record<string, string> = {
  ver: "Abriu um registro", listar: "Consultou uma lista", revelar: "Exibiu um campo protegido", exportar: "Exportou", imprimir: "Imprimiu", enviar: "Enviou",
  negado: "Acesso recusado", aprovado: "Aprovou", rejeitado: "Rejeitou", emergencia: "Acesso de emergência", politica: "Alterou a política de acesso",
};
const MOTIVOS: Record<string, string> = {
  ...ROTULOS_ACESSO,
  ...ROTULOS_SEGURANCA,
  retencao_alterada: "Retenção da trilha alterada",
  config_alterada: "Configuração da emergência alterada",
  encerrada_prazo: "Emergência encerrada pelo prazo",
  encerrada_pessoa: ROTULOS_SEGURANCA.encerrada,
  permissao: "Sem permissão",
};
const CANAIS: Record<string, string> = { api: "Sistema", mcp: "Agente (MCP)" };
const rotuloEvento = (e: string) => EVENTOS[e] ?? "Outro evento";

const hoje = () => hojeISO();
const diasAtras = (n: number) => somaDias(hojeISO(), -n);

function Tabela({ itens, comPessoa }: { itens: Item[]; comPessoa: boolean }) {
  const cols: ColunaResponsiva[] = [
    { id: "0", label: "Data e hora", prioridade: 2 as const },
    { id: "1", label: "Ação", prioridade: 1 as const, principal: true },
    ...(comPessoa ? [{ id: "2", label: "Usuário", prioridade: 1 as const }] : []),
    { id: "3", label: "Local", prioridade: 2 as const },
    { id: "4", label: "Itens", prioridade: 3 as const },
  ];
  return (
    <TabelaResponsiva rotulo="Trilha de acesso" className="table-wrap reveal seg-tabela" colunas={cols}>
      <table>
        <thead>
          <tr>{cols.map((c) => <th key={c.id}>{c.label}</th>)}</tr>
        </thead>
        <tbody>
          {itens.map((i) => (
            <tr key={i.id} data-testid="trilha-linha" data-evento={i.evento}>
              <td>{fmtDataHoraAno2(i.criado_em)}</td>
              <td className="seg-texto">
                <b>{rotuloEvento(i.evento)}{i.emergencia ? " · emergência" : ""}</b>
                <small className="muted">{[i.dominio ? (ROTULOS_DOMINIO_TRILHA[i.dominio] ?? i.dominio) : "", i.motivo ? (MOTIVOS[i.motivo] ?? (i.evento === "negado" ? "Sem autorização" : ROTULO_ACAO_DESCONHECIDA)) : ""].filter(Boolean).join(" · ") || "—"}</small>
              </td>
              {comPessoa && <td>{i.usuario_nome || (i.ator_tipo === "agente" ? "Agente" : "—")}</td>}
              <td>{CANAIS[i.canal] ?? i.canal}{i.ip ? ` · ${i.ip}` : ""}</td>
              <td>{i.quantidade ?? "—"}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </TabelaResponsiva>
  );
}

function Periodo({ de, ate, mudar }: { de: string; ate: string; mudar: (de: string, ate: string) => void }) {
  return (
    <>
      <Field label="De"><Input kind="data" value={de} max={ate} onChange={(e) => mudar(e.target.value, ate)} aria-label="De" /></Field>
      <Field label="Até"><Input kind="data" value={ate} min={de} onChange={(e) => mudar(de, e.target.value)} aria-label="Até" /></Field>
    </>
  );
}

/** Aba «Trilha de acesso»: lista filtrável, verificação de integridade e guarda. */
export function TrilhaAuditoria() {
  const toast = useToast();
  const qc = useQueryClient();
  const [de, setDe] = useState(() => diasAtras(30));
  const [ate, setAte] = useState(hoje);
  const [evento, setEvento] = useState("");
  const [canal, setCanal] = useState("");
  const [pagina, setPagina] = useState(1);
  const [verif, setVerif] = useState<{ integro: boolean; verificadas: number } | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const q = useQuery({
    queryKey: ["trilha-acesso", de, ate, evento, canal, pagina],
    queryFn: () => api.call(api.client.GET("/acesso/auditoria", { params: { query: { de, ate, evento: (evento || undefined) as never, canal: (canal || undefined) as never, page: pagina, per_page: 25 } } })) as Promise<Pagina>,
  });
  // erro-silencioso: só preenche o campo da guarda; o padrão (12 meses) vale se falhar
  const cfg = useQuery({ queryKey: ["trilha-acesso-config"], queryFn: () => api.call(api.client.GET("/acesso/auditoria/config")) as Promise<{ retencao_meses: number; definida: boolean }> });
  const [meses, setMeses] = useState<number | null>(null);
  const paginas = q.data ? Math.max(1, Math.ceil(q.data.total / q.data.per_page)) : 1;

  async function verificar() {
    setOcupado(true);
    try {
      const r = (await api.call(api.client.GET("/acesso/auditoria/integridade", { params: { query: { de, ate } } }))) as { integro: boolean; verificadas: number };
      setVerif(r);
    } catch (e) {
      toast(msgErro(e, "Não foi possível verificar a trilha."));
    } finally {
      setOcupado(false);
    }
  }
  async function guardar() {
    const v = meses ?? cfg.data?.retencao_meses ?? 12;
    setOcupado(true);
    try {
      await api.call(api.client.PUT("/acesso/auditoria/config", { body: { retencao_meses: v } }));
      toast("Retenção da trilha salva.");
      await qc.invalidateQueries({ queryKey: ["trilha-acesso-config"] });
      await qc.invalidateQueries({ queryKey: ["trilha-acesso"] });
    } catch (e) {
      toast(msgErro(e, "Não foi possível salvar."));
    } finally {
      setOcupado(false);
    }
  }

  return (
    <section data-testid="trilha-acesso" aria-label="Trilha de acesso">
      <p className="muted seg-intro">Registro de quem abriu, exportou, imprimiu ou teve o acesso recusado a dados sensíveis. São armazenados apenas o evento e o local, nunca o conteúdo lido. Cada linha é encadeada à anterior: se o histórico for alterado, a verificação indica onde.</p>
      <div className="seg-filtros seg-trilha-filtros">
        <Periodo de={de} ate={ate} mudar={(a, b) => { setDe(a); setAte(b); setPagina(1); setVerif(null); }} />
        <Select className="mini" value={evento} onChange={(e) => { setEvento(e.target.value); setPagina(1); }} placeholder="Evento: todos"
          options={Object.entries(EVENTOS).map(([value, label]) => ({ value, label }))} aria-label="Evento" />
        <Select className="mini" value={canal} onChange={(e) => { setCanal(e.target.value); setPagina(1); }} placeholder="Canal: todos"
          options={Object.entries(CANAIS).map(([value, label]) => ({ value, label }))} aria-label="Canal" />
      </div>
      {q.isPending && <Spinner />}
      {q.error && <ErroCarregar q={q} oque="a trilha de acesso" />}
      {q.data && q.data.items.length === 0 && <Empty icon={<Fingerprint size={28} />} title="Nenhum registro no período" text="Ajuste as datas ou os filtros." />}
      {q.data && q.data.items.length > 0 && (
        <>
          <Tabela itens={q.data.items} comPessoa />
          {paginas > 1 && (
            <div className="seg-pag">
              <BotoesPagina pagina={pagina} total={q.data.total} tamanho={q.data.per_page} paginar={setPagina} meio={<span className="muted">Página {pagina} de {paginas}</span>} />
            </div>
          )}
        </>
      )}
      <section className="seg-card reveal" aria-label="Integridade e retenção">
        <h3>Integridade e retenção</h3>
        <div className="seg-rodape seg-rodape-esq">
          <button className="btn" disabled={ocupado} onClick={() => void verificar()} data-testid="trilha-verificar">Verificar a integridade do período</button>
        </div>
        {verif && (
          <p role="status" data-testid="trilha-resultado" className={verif.integro ? "seg-nota" : "seg-erro"}>
            {verif.integro ? `Íntegra: ${verif.verificadas} linhas conferidas, nenhuma alterada.` : "Atenção: a cadeia foi quebrada neste período. Informe o suporte."}
          </p>
        )}
        <Field label="Manter a trilha por (meses)" hint="De 6 a 60. O expurgo ocorre apenas se a plataforma o ativar; nunca exclui um mês recente.">
          <InputInteiro value={meses ?? cfg.data?.retencao_meses ?? 12} onChange={setMeses} min={6} max={60} aria-label="Meses de retenção" />
        </Field>
        <div className="seg-rodape">
          <button className="btn primary" disabled={ocupado || cfg.isPending} onClick={() => void guardar()} data-testid="trilha-guardar">Salvar retenção</button>
        </div>
      </section>
    </section>
  );
}

/** «Meu histórico de acesso»: o que a própria pessoa (e os agentes ligados a ela) fez nos dados sensíveis. */
export function MeuHistoricoAcesso() {
  const [pagina, setPagina] = useState(1);
  const q = useQuery({
    queryKey: ["meu-historico-acesso", pagina],
    queryFn: () => api.call(api.client.GET("/eu/acesso/historico", { params: { query: { de: diasAtras(90), ate: hoje(), page: pagina, per_page: 10 } } })) as Promise<Pagina>,
  });
  const paginas = q.data ? Math.max(1, Math.ceil(q.data.total / q.data.per_page)) : 1;
  return (
    <section className="seg-card reveal" aria-label="Meu histórico de acesso" data-testid="meu-historico-acesso">
      <h3>Meu histórico de acesso</h3>
      <p className="muted seg-intro">Dados sensíveis abertos, exportados ou impressos por você (e pelos agentes que você conectou) nos últimos 90 dias. Visível apenas para você.</p>
      {q.isPending && <Spinner />}
      {q.error && <ErroCarregar q={q} oque="o seu histórico de acesso" />}
      {q.data && q.data.items.length === 0 && <Empty icon={<Fingerprint size={28} />} title="Nenhum registro" text="Os acessos a dados sensíveis (abertura ou exportação) aparecem aqui." />}
      {q.data && q.data.items.length > 0 && (
        <>
          <Tabela itens={q.data.items} comPessoa={false} />
          {paginas > 1 && (
            <div className="seg-pag">
              <BotoesPagina pagina={pagina} total={q.data.total} tamanho={q.data.per_page} paginar={setPagina} meio={<span className="muted">Página {pagina} de {paginas}</span>} />
            </div>
          )}
        </>
      )}
    </section>
  );
}
