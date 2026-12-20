import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { errosDeCampos, msgErro } from "../lib/erro";
import { useLojas } from "../lib/listas-apoio";
import { apiNum, numeroAte } from "../lib/numeros";
import { api } from "../lib/session";
import { ErroCarregar, ErroOpcoes } from "../ui/ErroCarregar";
import { Empty, Field, Input, Select, Spinner, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { Segmentado } from "./GrupoMatriz";
import "./GrupoMatriz.css";
import "./AcessoLimites.css";

// Aba «Limites» dos grupos de acesso (PERM-08, docs/modulos/permissoes-v2.md §5.4 e §10; design/permissoes-v2-preview.html, «Limites»):
// o valor livre e o teto de cada limite por empresa, loja, grupo e pessoa, e a visão efetiva de uma pessoa com a origem de cada número.
// O desconto máximo do funcionário e a alçada continuam sendo editados nos cadastros de origem: aqui aparecem só para leitura.
// Os limites novos só valem nos módulos em modo «ativo»; nos demais vale a regra de hoje (regra 11).

type Tipo = "empresa" | "loja" | "grupo" | "usuario";
type Papel = "valor" | "padrao" | "teto";
type Faixa = { livre: string; teto: string };
type Catalogo = Schemas["ChaveLimite"];
type Fonte = Schemas["FonteLimite"];

const TIPOS: { v: Tipo; t: string; dica: string }[] = [
  { v: "empresa", t: "Empresa", dica: "Padrão e teto da empresa inteira" },
  { v: "loja", t: "Loja", dica: "Padrão e teto de uma loja" },
  { v: "grupo", t: "Grupo", dica: "Valor do grupo de acesso" },
  { v: "usuario", t: "Pessoa", dica: "Valor só desta pessoa (substitui o dos grupos)" },
];
const MODO: Record<string, string> = { compat: "Compat", sombra: "Sombra", ativo: "Ativo" };
const PAPEL_TEXTO: Record<Papel, string> = { valor: "Valor", padrao: "Padrão (vale quando ninguém define)", teto: "Teto (corta)" };
const FONTE_TEXTO: Record<string, string> = { usuario: "a pessoa", grupo: "grupo", loja: "loja", empresa: "empresa", compat: "regra de hoje", nenhuma: "sem limite" };

const chaveLinha = (chave: string, papel: Papel) => `${chave}|${papel}`;

/** Papéis que o sujeito aceita (a mesma regra do servidor: iam/limites.go, papelValido). */
export function papeisDoSujeito(tipo: Tipo, tipoGrupo?: string): Papel[] {
  if (tipo === "empresa" || tipo === "loja") return ["padrao", "teto"];
  if (tipo === "grupo") return tipoGrupo === "restricao" ? ["teto"] : ["valor"];
  return ["valor"];
}

/** Linha mantida pelo cadastro antigo: desconto máximo do funcionário (pessoa) e alçada (empresa e loja, «padrão»). */
function legadoDoSlot(tipo: Tipo, papel: Papel, c: Catalogo): string {
  if (!c.legado) return "";
  if (c.chave === "vendas.desconto_pedido_pct") return tipo === "usuario" && papel === "valor" ? "Vem do cadastro do funcionário (desconto máximo)." : "";
  return (tipo === "empresa" || tipo === "loja") && papel === "padrao" ? "Vem da Alçada (Configurações)." : "";
}

function valor(v: string | null | undefined, unidade: string): string {
  if (v === null || v === undefined || v === "") return "sem limite";
  const n = numeroAte(Number(v), 4);
  return unidade === "%" ? `${n}%` : unidade === "R$" ? `R$ ${n}` : unidade ? `${n} ${unidade}` : n;
}
const fonteTexto = (f?: Fonte) => (f ? `${FONTE_TEXTO[f.tipo] ?? f.tipo}${f.nome ? ` · ${f.nome}` : ""}${f.papel === "teto" ? " (teto)" : ""}` : "");

export function AcessoLimites() {
  const [tipo, setTipo] = useState<Tipo>("empresa");
  const [sujeito, setSujeito] = useState("");
  const catalogo = useQuery({ queryKey: ["limites-catalogo"], queryFn: () => api.call(api.client.GET("/acesso/limites/catalogo")) });
  const lojas = useLojas();
  const grupos = useQuery({ queryKey: ["grupos"], queryFn: () => api.call(api.client.GET("/grupos-acesso")) });
  const pessoas = useQuery({ queryKey: ["acesso-pessoas"], queryFn: () => api.call(api.client.GET("/acesso/pessoas")), enabled: tipo === "usuario" });
  const opcoes = useMemo(() => {
    if (tipo === "loja") return (lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }));
    if (tipo === "grupo") return (grupos.data ?? []).map((g) => ({ value: g.id, label: `${g.nome}${g.tipo && g.tipo !== "papel" ? ` (${g.tipo === "restricao" ? "restrição" : "complemento"})` : ""}` }));
    if (tipo === "usuario") return (pessoas.data ?? []).map((p) => ({ value: p.id, label: `${p.nome} · ${p.email}` }));
    return [];
  }, [tipo, lojas.data, grupos.data, pessoas.data]);
  const tipoDoGrupo = tipo === "grupo" ? grupos.data?.find((g) => g.id === sujeito)?.tipo : undefined;
  const escolher = (t: Tipo) => {
    setTipo(t);
    setSujeito("");
  };
  const pronto = tipo === "empresa" || !!sujeito;
  return (
    <div className="acesso-limites" data-testid="acesso-limites">
      <p className="muted">
        O que cada pessoa pode fazer até um valor. <b>Livre até</b> é o que passa sem pedir nada; acima disso pede aprovação e, acima do <b>teto</b>, é negado. A pessoa vale mais que os grupos; os grupos, mais que a loja e a empresa; o teto da loja, da empresa e das restrições sempre corta. Só valem nos módulos em modo ativo: nos demais, vale a regra de hoje.
      </p>
      <div className="lim-escolha">
        <Field label="Limites de" como="grupo">
          <Segmentado rotulo="Limites de" valor={tipo} testid="lim-tipo" opcoes={TIPOS} aoEscolher={escolher} />
        </Field>
        {tipo !== "empresa" && (
          <Field label={tipo === "loja" ? "Loja" : tipo === "grupo" ? "Grupo" : "Pessoa"}>
            <Select value={sujeito} placeholder="Escolha" onChange={(e) => setSujeito(e.target.value)} options={opcoes} data-testid="lim-sujeito" />
          </Field>
        )}
      </div>
      {tipo === "loja" && <ErroOpcoes q={lojas} oque="as lojas" />}
      {tipo === "grupo" && <ErroOpcoes q={grupos} oque="os grupos" />}
      {tipo === "usuario" && <ErroOpcoes q={pessoas} oque="as pessoas" />}
      {catalogo.isPending ? <Spinner /> : !catalogo.data ? <ErroCarregar q={catalogo} oque="o catálogo de limites" /> : !pronto ? (
        <Empty title="Escolha para quem são os limites" />
      ) : (
        <Editor key={`${tipo}:${sujeito}`} tipo={tipo} sujeitoId={tipo === "empresa" ? undefined : sujeito} tipoGrupo={tipoDoGrupo} catalogo={catalogo.data} />
      )}
      {tipo === "usuario" && sujeito && <Efetivo key={sujeito} pessoaId={sujeito} />}
    </div>
  );
}

function Editor({ tipo, sujeitoId, tipoGrupo, catalogo }: { tipo: Tipo; sujeitoId?: string; tipoGrupo?: string; catalogo: Catalogo[] }) {
  const toast = useToast();
  const qc = useQueryClient();
  const dados = useQuery({
    queryKey: ["limites", tipo, sujeitoId ?? "empresa"],
    queryFn: () => api.call(api.client.GET("/acesso/limites", { params: { query: { sujeito_tipo: tipo, ...(sujeitoId ? { sujeito_id: sujeitoId } : {}) } } })),
  });
  const papeis = papeisDoSujeito(tipo, tipoGrupo);
  const editaveis = catalogo.filter((c) => c.editavel);
  const [faixas, setFaixas] = useState<Record<string, Faixa>>({});
  const [erros, setErros] = useState<Record<string, string>>({});
  useEffect(() => {
    if (!dados.data) return;
    const f: Record<string, Faixa> = {};
    for (const l of dados.data.limites) f[chaveLinha(l.chave, l.papel_regra)] = { livre: l.livre_ate ?? "", teto: l.teto ?? "" };
    setFaixas(f);
    setErros({});
  }, [dados.data]);
  const alterar = (k: string, parcial: Partial<Faixa>) => setFaixas((f) => ({ ...f, [k]: { ...(f[k] ?? { livre: "", teto: "" }), ...parcial } }));
  // A ordem enviada é a das linhas da tela; o servidor aponta o erro por posição («limites[2].teto»).
  const salvar = async () => {
    setErros({});
    const enviadas: { chave: string; papel: Papel; livre: string; teto: string }[] = [];
    for (const c of editaveis)
      for (const p of papeis) {
        const f = faixas[chaveLinha(c.chave, p)];
        if (!f || (!f.livre.trim() && !f.teto.trim()) || legadoDoSlot(tipo, p, c)) continue;
        enviadas.push({ chave: c.chave, papel: p, livre: f.livre, teto: f.teto });
      }
    try {
      await api.call(
        api.client.PUT("/acesso/limites", {
          body: {
            sujeito_tipo: tipo,
            sujeito_id: sujeitoId,
            limites: enviadas.map((e) => ({ chave: e.chave, papel_regra: e.papel, livre_ate: apiNum(e.livre) || undefined, teto: apiNum(e.teto) || undefined })),
          },
        }),
      );
      qc.invalidateQueries({ queryKey: ["limites", tipo, sujeitoId ?? "empresa"] });
      qc.invalidateQueries({ queryKey: ["limites-efetivos"] });
      toast("Limites salvos.");
    } catch (e) {
      const porLinha: Record<string, string> = {};
      let geral = "";
      if (e instanceof ApiError) {
        for (const [campo, msg] of Object.entries(errosDeCampos(e))) {
          const m = /^limites\[(\d+)\]\.(\w+)/.exec(campo);
          const alvo = m ? enviadas[Number(m[1])] : undefined;
          if (alvo) porLinha[chaveLinha(alvo.chave, alvo.papel)] ||= msg;
          else geral ||= msg;
        }
      }
      setErros(Object.keys(porLinha).length ? { ...porLinha, ...(geral ? { _: geral } : {}) } : { _: msgErro(e, "Não foi possível salvar os limites.") });
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar);
  if (dados.isPending) return <Spinner />;
  if (!dados.data) return <ErroCarregar q={dados} oque="os limites" />;
  const modos = dados.data.modos;
  const legados = new Map(dados.data.limites.filter((l) => l.legado).map((l) => [chaveLinha(l.chave, l.papel_regra), l]));
  return (
    <section className="lim-bloco" aria-label={`Limites de ${dados.data.nome}`} data-testid="lim-editor">
      <h3>{dados.data.nome}</h3>
      <p className="muted">
        {Object.keys(modos).length > 0 ? <>Módulos com controle novo: {Object.entries(modos).map(([m, v]) => <span key={m} className="ap-chip ap-chip-modo">{m === "*" ? "todos" : m}: {MODO[v] ?? v}</span>)}</> : <>Nenhum módulo usa o controle novo ainda (modo compat): salvar aqui não muda o que vale hoje.</>}
      </p>
      {editaveis.map((c) => (
        <div className="lim-chave" key={c.chave} data-testid={`lim-chave-${c.chave}`}>
          <div className="lim-nome">
            <b>{c.nome}</b> <small className="muted mono">{c.chave}</small>
            <div><small className="muted">{c.direcao === "min" ? "Quanto menor, mais permissivo." : "Quanto maior, mais permissivo."} {c.exclusivo ? "A aprovação começa no próprio valor." : "Até o valor, passa livre."}</small></div>
          </div>
          {papeis.map((p) => {
            const k = chaveLinha(c.chave, p);
            const f = faixas[k] ?? { livre: "", teto: "" };
            const legado = legadoDoSlot(tipo, p, c);
            const erro = erros[k];
            return (
              <div className="lim-faixa" key={k} data-testid={`lim-linha-${c.chave}-${p}`}>
                {papeis.length > 1 && <div className="lim-papel">{PAPEL_TEXTO[p]}</div>}
                <Field label={`Livre até (${c.unidade})`} error={erro}>
                  <Input inputMode="decimal" value={legado ? (legados.get(k)?.livre_ate ?? "") : f.livre} disabled={!!legado} placeholder="sem limite" onChange={(e) => alterar(k, { livre: e.target.value })} data-testid={`lim-livre-${c.chave}-${p}`} />
                </Field>
                <Field label={`Teto, com aprovação até (${c.unidade})`}>
                  <Input inputMode="decimal" value={legado ? (legados.get(k)?.teto ?? "") : f.teto} disabled={!!legado} placeholder="sem teto" onChange={(e) => alterar(k, { teto: e.target.value })} data-testid={`lim-teto-${c.chave}-${p}`} />
                </Field>
                {legado && <small className="muted lim-legado" data-testid={`lim-legado-${c.chave}-${p}`}>{legado} Altere por lá: o limite daqui acompanha.</small>}
              </div>
            );
          })}
        </div>
      ))}
      {editaveis.length === 0 && <Empty title="Nenhum limite configurável ainda" />}
      {erros._ && <p role="alert" className="lim-erro" data-testid="lim-erro">{erros._}</p>}
      <div className="ap-acoes">
        <button className="btn primary" type="button" disabled={ocupado} aria-busy={ocupado} onClick={executar} data-testid="lim-salvar">Salvar limites</button>
      </div>
    </section>
  );
}

function Efetivo({ pessoaId }: { pessoaId: string }) {
  const [loja, setLoja] = useState("");
  const lojas = useLojas();
  const q = useQuery({
    queryKey: ["limites-efetivos", pessoaId, loja],
    queryFn: () => api.call(api.client.GET("/acesso/pessoas/{id}/limites", { params: { path: { id: pessoaId }, query: loja ? { loja_id: loja } : {} } })),
  });
  return (
    <section className="lim-bloco" aria-label="Limite efetivo" data-testid="lim-efetivo">
      <h3>Limite efetivo{q.data ? ` de ${q.data.pessoa}` : ""}</h3>
      <p className="muted">O que vale para esta pessoa, de onde vem cada número e o que teria valido antes do controle novo.</p>
      <ErroOpcoes q={lojas} oque="as lojas" />
      <Field label="Loja em que trabalha (opcional)">
        <Select value={loja} placeholder="Sem loja" onChange={(e) => setLoja(e.target.value)} options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} data-testid="lim-efetivo-loja" />
      </Field>
      {q.isPending ? <Spinner /> : !q.data ? <ErroCarregar q={q} oque="o limite efetivo" /> : q.data.linhas.map((l) => (
        <div className="lim-ef-linha" key={l.chave} data-testid={`lim-efetivo-${l.chave}`}>
          <div className="lim-nome">
            <b>{l.nome}</b> <small className="muted mono">{l.chave}</small>
            <div><small className="muted">Livre: {fonteTexto(l.fonte_livre)} · Teto: {fonteTexto(l.fonte_teto)}{l.cortado_por ? ` · cortado por ${fonteTexto(l.cortado_por)}` : ""}</small></div>
          </div>
          <div className="ap-chips">
            <span className={`ap-chip ${l.em_vigor ? "ok" : ""}`} data-testid={`lim-efetivo-${l.chave}-vigor`}>{l.em_vigor ? "Vale o novo" : "Vale o de hoje"}</span>
            <span className="ap-chip" data-testid={`lim-efetivo-${l.chave}-livre`}>livre: {valor(l.livre, l.unidade)}</span>
            <span className="ap-chip" data-testid={`lim-efetivo-${l.chave}-teto`}>teto: {valor(l.teto, l.unidade)}</span>
            {l.aplicada && <span className="ap-chip" data-testid={`lim-efetivo-${l.chave}-hoje`}>hoje: {valor(l.hoje_livre, l.unidade)}</span>}
            <span className="ap-chip">{MODO[l.modo] ?? l.modo}</span>
          </div>
        </div>
      ))}
    </section>
  );
}
