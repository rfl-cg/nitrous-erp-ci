import { useState } from "react";
import { msgErro, get, put } from "../api";
import { num } from "../format";
import type { CatalogoPlanos, PlanoCatalogo } from "../tipos";
import { Camada, Card, Chip, Estado, useCarga, useToast } from "../ui";

// EMP-04: os planos vêm do catálogo da plataforma; estes nomes só valem até ele carregar. Um hook só para as telas «Empresas» e «Custos».
const PLANO_PADRAO: Record<string, string> = { essencial: "Essencial", pro: "Pro", plus: "Plus" };
export function usePlanos() {
  const c = useCarga(() => get<CatalogoPlanos>("/plataforma/planos"), []);
  const nomes: Record<string, string> = { ...PLANO_PADRAO };
  c.dados?.itens.forEach((p) => { nomes[p.codigo] = p.nome; });
  return { nomes, ativos: (c.dados?.itens ?? []).filter((p) => p.ativo), testeDias: c.dados?.teste_dias };
}

const limite = (n?: number) => (n == null ? "Sem limite" : num(n));

/** EMP-04: catálogo de planos da plataforma (limites de usuários e lojas) e dias de teste das empresas novas. Toda mudança vai para a auditoria. */
export function PlanosTela() {
  const c = useCarga(() => get<CatalogoPlanos>("/plataforma/planos"), []);
  const [editando, setEditando] = useState<PlanoCatalogo | "novo" | null>(null);
  const [dias, setDias] = useState(false);
  return (
    <section className="scr" aria-labelledby="h-planos">
      <div className="page-head">
        <div><div className="eyebrow">EMP-04 · Planos e período de teste</div><h1 id="h-planos">Planos</h1></div>
        <div className="actions"><button className="btn primary" onClick={() => setEditando("novo")}>Novo plano</button></div>
      </div>
      <Estado c={c} linhas={4}>{(cat) => (
        <div className="grid">
          <Card classe="s8" titulo="Catálogo" sub="Limite vazio = sem limite. Os limites valem para empresas ativas; no teste a empresa usa tudo." plano>
            <div className="tw stack">
              <table className="tbl-cards">
                <thead><tr><th>Plano</th><th className="r">Usuários</th><th className="r">Lojas</th><th className="r">Empresas</th><th>Situação</th><th /></tr></thead>
                <tbody>{cat.itens.map((p) => (
                  <tr key={p.codigo}>
                    <td data-l="Plano"><b>{p.nome}</b><div className="muted mono">{p.codigo}</div></td>
                    <td data-l="Usuários" className="r num">{limite(p.max_usuarios)}</td>
                    <td data-l="Lojas" className="r num">{limite(p.max_lojas)}</td>
                    <td data-l="Empresas" className="r num">{num(p.empresas)}</td>
                    <td data-l="Situação"><Chip tom={p.ativo ? "ok" : ""} apagado={!p.ativo}>{p.ativo ? "Ativo" : "Desativado"}</Chip></td>
                    <td className="r"><button className="btn sm" onClick={() => setEditando(p)} aria-label={`Editar ${p.nome}`}>Editar</button></td>
                  </tr>
                ))}</tbody>
              </table>
            </div>
          </Card>
          <Card classe="s4" titulo="Teste das empresas novas" acao={<button className="btn sm" onClick={() => setDias(true)}>Mudar</button>}>
            <div className="days" data-testid="teste-dias">{cat.teste_dias}<small>dias</small></div>
            <p className="note">Vale só para empresas que se cadastrarem daqui para a frente. Para uma empresa que já existe, use «Estender teste» na ficha dela.</p>
          </Card>
          {editando ? <EditarPlano plano={editando === "novo" ? null : editando} fechar={() => setEditando(null)} feito={() => { setEditando(null); c.recarregar(); }} /> : null}
          {dias ? <EditarDias atual={cat.teste_dias} fechar={() => setDias(false)} feito={() => { setDias(false); c.recarregar(); }} /> : null}
        </div>
      )}</Estado>
    </section>
  );
}

function EditarPlano({ plano, fechar, feito }: { plano: PlanoCatalogo | null; fechar: () => void; feito: () => void }) {
  const toast = useToast();
  const [codigo, setCodigo] = useState(plano?.codigo ?? "");
  const [nome, setNome] = useState(plano?.nome ?? "");
  const [usuarios, setUsuarios] = useState(plano?.max_usuarios?.toString() ?? "");
  const [lojas, setLojas] = useState(plano?.max_lojas?.toString() ?? "");
  const [ativo, setAtivo] = useState(plano?.ativo ?? true);
  const [motivo, setMotivo] = useState("");
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  async function salvar() {
    if (motivo.trim().length < 10) return setErro("Escreva o motivo com pelo menos 10 caracteres.");
    setOcupado(true);
    setErro("");
    try {
      await put(`/plataforma/planos/${plano?.codigo ?? codigo.trim()}`, {
        nome: nome.trim(), descricao: plano?.descricao ?? "", ordem: plano?.ordem ?? 10, modulos: plano?.modulos ?? [], ativo,
        ...(usuarios ? { max_usuarios: Number(usuarios) } : {}), ...(lojas ? { max_lojas: Number(lojas) } : {}), motivo: motivo.trim(),
      });
      toast("Plano salvo");
      feito();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar."));
    } finally {
      setOcupado(false);
    }
  }
  return (
    <Camada aberta tipo="modal" fechar={fechar} rotuloId="m-plano">
      <h2 id="m-plano">{plano ? `Editar ${plano.nome}` : "Novo plano"}</h2>
      {plano ? null : <label className="field" style={{ marginBottom: 12 }}>Código (letras minúsculas, números e «_»)<input className="in" data-foco value={codigo} maxLength={32} onChange={(e) => setCodigo(e.target.value.toLowerCase())} /></label>}
      <label className="field" style={{ marginBottom: 12 }}>Nome<input className="in" value={nome} maxLength={60} onChange={(e) => setNome(e.target.value)} /></label>
      <label className="field" style={{ marginBottom: 12 }}>Máximo de usuários (vazio = sem limite)<input className="in" type="number" inputMode="numeric" min={1} value={usuarios} onChange={(e) => setUsuarios(e.target.value)} /></label>
      <label className="field" style={{ marginBottom: 12 }}>Máximo de lojas (vazio = sem limite)<input className="in" type="number" inputMode="numeric" min={1} value={lojas} onChange={(e) => setLojas(e.target.value)} /></label>
      <label className="field" style={{ marginBottom: 12, flexDirection: "row", gap: 8, alignItems: "center", minHeight: 44 }}><input type="checkbox" checked={ativo} onChange={(e) => setAtivo(e.target.checked)} /> Plano ativo (pode ser escolhido para uma empresa)</label>
      <label className="field">Motivo (obrigatório, mín. 10 caracteres)<textarea className="ta" maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} placeholder="Ex.: novo plano para redes com várias lojas" /></label>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : <div className="hint">Fica no registro de auditoria.</div>}
      <div className="foot"><button className="btn" onClick={fechar}>Cancelar</button><button className="btn primary" disabled={ocupado || !nome.trim() || (!plano && !codigo.trim())} aria-busy={ocupado} onClick={salvar}>Salvar</button></div>
    </Camada>
  );
}

function EditarDias({ atual, fechar, feito }: { atual: number; fechar: () => void; feito: () => void }) {
  const toast = useToast();
  const [dias, setDias] = useState(String(atual));
  const [motivo, setMotivo] = useState("");
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  async function salvar() {
    if (motivo.trim().length < 10) return setErro("Escreva o motivo com pelo menos 10 caracteres.");
    setOcupado(true);
    setErro("");
    try {
      await put("/plataforma/teste-dias", { dias: Number(dias), motivo: motivo.trim() });
      toast("Dias de teste salvos");
      feito();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar."));
    } finally {
      setOcupado(false);
    }
  }
  return (
    <Camada aberta tipo="modal" fechar={fechar} rotuloId="m-dias">
      <h2 id="m-dias">Dias de teste</h2>
      <p>Quantos dias de teste uma empresa nova recebe ao se cadastrar (1 a 90).</p>
      <label className="field" style={{ marginBottom: 12 }}>Dias<input className="in" data-foco type="number" inputMode="numeric" min={1} max={90} value={dias} onChange={(e) => setDias(e.target.value)} /></label>
      <label className="field">Motivo (obrigatório, mín. 10 caracteres)<textarea className="ta" maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} placeholder="Ex.: campanha de lançamento do mês" /></label>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : <div className="hint">Fica no registro de auditoria.</div>}
      <div className="foot"><button className="btn" onClick={fechar}>Cancelar</button><button className="btn primary" disabled={ocupado} aria-busy={ocupado} onClick={salvar}>Salvar</button></div>
    </Camada>
  );
}
