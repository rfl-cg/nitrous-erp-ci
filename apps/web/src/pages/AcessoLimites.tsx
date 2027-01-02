import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { errosDeCampos, msgErro } from "../lib/erro";
import { useFormas, useLojas } from "../lib/listas-apoio";
import { apiNum, microDeUsd, numeroAte, usdDeMicro, usdDeMicroEditavel } from "../lib/numeros";
import { api } from "../lib/session";
import { ErroCarregar, ErroOpcoes } from "../ui/ErroCarregar";
import { Empty, Field, Input, Select, Spinner, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { useTabelas } from "./itens/comum";
import { Segmentado } from "./GrupoMatriz";
import "./GrupoMatriz.css";
import "./AcessoLimites.css";
import { usePerguntaNoCelular } from "./secoesNoCelular";
import { quemRecebe } from "./secoesNoCelular";

// Aba «Limites» dos grupos de acesso (PERM-08, docs/modulos/permissoes-v2.md §5.4 e §10; design/permissoes-v2-preview.html, «Limites»):
// o valor livre e o teto de cada limite por empresa, loja, grupo e pessoa, e a visão efetiva de uma pessoa com a origem de cada número.
// O desconto máximo do funcionário e a alçada continuam sendo editados nos cadastros de origem: aqui aparecem só para leitura.
// Os limites novos só valem nos módulos em modo «ativo»; nos demais vale a regra de hoje (regra 11).

type Tipo = "empresa" | "loja" | "grupo" | "usuario";
type Papel = "valor" | "padrao" | "teto";
type Faixa = { livre: string; teto: string; ids?: string[]; aprov?: string[] };
type Catalogo = Schemas["ChaveLimite"];
type Fonte = Schemas["FonteLimite"];

const TIPOS: { v: Tipo; t: string; dica: string }[] = [
  { v: "empresa", t: "Empresa", dica: "Padrão e teto da empresa inteira" },
  { v: "loja", t: "Loja", dica: "Padrão e teto de uma loja" },
  { v: "grupo", t: "Grupo", dica: "Valor do grupo de acesso" },
  { v: "usuario", t: "Pessoa", dica: "Valor apenas desta pessoa (substitui o dos grupos)" },
];
const MODO: Record<string, string> = { compat: "Compat", sombra: "Sombra", ativo: "Ativo" };
const PAPEL_TEXTO: Record<Papel, string> = { valor: "Valor", padrao: "Padrão (aplicado quando não há definição)", teto: "Teto (limita)" };
const FONTE_TEXTO: Record<string, string> = { usuario: "a pessoa", grupo: "grupo", loja: "loja", empresa: "empresa", compat: "regra atual", nenhuma: "sem limite" };

const chaveLinha = (chave: string, papel: Papel) => `${chave}|${papel}`;
const PISO = "vendas.preco_minimo_tabela";
const temValor = (f: Faixa) => !!(f.livre.trim() || f.teto.trim() || f.ids?.length || f.aprov?.length);
// Chave «sim ou não» guardada como faixa: 1/1 permitido, 0/1 com aprovação, 0/0 não.
const SIM_NAO = [
  { value: "", label: "Sem limite" },
  { value: "1/1", label: "Permitido" },
  { value: "0/1", label: "Com aprovação" },
  { value: "0/0", label: "Não permitido" },
];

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

// Os gastos de IA são guardados em micro-dólares; aqui se mostram e se digitam em dólares.
const MICRO_USD = "micro-US$";

function valor(v: string | null | undefined, unidade: string): string {
  if (v === null || v === undefined || v === "") return "sem limite";
  if (unidade === MICRO_USD) return usdDeMicro(Number(v));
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
        O que cada pessoa pode fazer até um valor. <b>Livre até</b> é o limite sem solicitação; acima dele exige aprovação e, acima do <b>teto</b>, é negado. A regra da pessoa prevalece sobre a dos grupos; a dos grupos, sobre a da loja e da empresa; o teto da loja, da empresa e das restrições sempre limita. Válidos apenas nos módulos em modo ativo: nos demais, aplica-se a regra atual. A exceção é «Aprovar até», válido sempre que preenchido.
      </p>
      <div className="lim-escolha">
        <Field label="Limites de" como="grupo">
          <Segmentado rotulo="Limites de" valor={tipo} testid="lim-tipo" opcoes={TIPOS} aoEscolher={escolher} />
        </Field>
        {tipo !== "empresa" && (
          <Field label={tipo === "loja" ? "Loja" : tipo === "grupo" ? "Grupo" : "Pessoa"}>
            <Select value={sujeito} placeholder="Selecione" onChange={(e) => setSujeito(e.target.value)} options={opcoes} data-testid="lim-sujeito" />
          </Field>
        )}
      </div>
      {tipo === "loja" && <ErroOpcoes q={lojas} oque="as lojas" />}
      {tipo === "grupo" && <ErroOpcoes q={grupos} oque="os grupos" />}
      {tipo === "usuario" && <ErroOpcoes q={pessoas} oque="as pessoas" />}
      {catalogo.isPending ? <Spinner /> : !catalogo.data ? <ErroCarregar q={catalogo} oque="o catálogo de limites" /> : !pronto ? (
        <Empty title="Selecione a quem se aplicam os limites" />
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
  const pergunta = usePerguntaNoCelular();
  useEffect(() => {
    if (!dados.data) return;
    const f: Record<string, Faixa> = {};
    const emUsd = new Set(catalogo.filter((c) => c.unidade === MICRO_USD).map((c) => c.chave));
    for (const l of dados.data.limites) {
      let livre = l.livre_ate ?? "";
      let teto = l.teto ?? "";
      if (emUsd.has(l.chave)) {
        // sem faixa de aprovação: um valor só, o menor dos dois (é o que o servidor aplica)
        const usados = [livre, teto].filter((v) => v !== "").map(Number);
        livre = teto = usados.length ? usdDeMicroEditavel(String(Math.min(...usados))) : "";
      }
      f[chaveLinha(l.chave, l.papel_regra)] = { livre, teto, ids: l.permitidos ?? [], aprov: l.com_aprovacao ?? [] };
    }
    setFaixas(f);
    setErros({});
  }, [dados.data, catalogo]);
  const alterar = (k: string, parcial: Partial<Faixa>) => setFaixas((f) => ({ ...f, [k]: { ...(f[k] ?? { livre: "", teto: "" }), ...parcial } }));
  // A ordem enviada é a das linhas da tela; o servidor aponta o erro por posição («limites[2].teto»).
  const salvar = async () => {
    if (!(await pergunta.perguntar("Alterar os limites?", `Os novos limites valem para ${quemRecebe(tipo, dados.data?.nome)}.`, "Alterar limites"))) return;
    setErros({});
    const enviadas: { chave: string; papel: Papel; livre: string; teto: string; ids?: string[]; aprov?: string[] }[] = [];
    for (const c of editaveis)
      for (const p of papeis) {
        const f = faixas[chaveLinha(c.chave, p)];
        if (!f || !temValor(f) || legadoDoSlot(tipo, p, c)) continue;
        const lista = c.tipo === "conjunto";
        const api = (v: string) => (lista ? "" : c.unidade === MICRO_USD ? microDeUsd(apiNum(v)) : apiNum(v));
        enviadas.push({ chave: c.chave, papel: p, livre: api(f.livre), teto: api(f.teto), ids: lista ? (f.ids ?? []) : undefined, aprov: lista ? (f.aprov ?? []) : undefined });
      }
    try {
      await api.call(
        api.client.PUT("/acesso/limites", {
          body: {
            sujeito_tipo: tipo,
            sujeito_id: sujeitoId,
            limites: enviadas.map((e) => ({ chave: e.chave, papel_regra: e.papel, livre_ate: e.livre || undefined, teto: e.teto || undefined, permitidos: e.ids, com_aprovacao: e.aprov })),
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
        {Object.keys(modos).length > 0 ? <>Módulos com controle novo: {Object.entries(modos).map(([m, v]) => <span key={m} className="ap-chip ap-chip-modo">{m === "*" ? "todos" : m}: {MODO[v] ?? v}</span>)}</> : <>Nenhum módulo usa o controle novo ainda (modo compat): salvar aqui não altera a regra atual, exceto «Aprovar até».</>}
      </p>
      {editaveis.map((c) => (
        <div className="lim-chave" key={c.chave} data-testid={`lim-chave-${c.chave}`}>
          <div className="lim-nome">
            <b>{c.nome}</b> <small className="muted mono">{c.chave}</small>
            <div><small className="muted">{c.tipo !== "numero" ? c.conferida_em : c.unidade === MICRO_USD ? "Em dólares, sem aprovação: ao exceder o valor, a IA é bloqueada." : `${c.direcao === "min" ? "Quanto menor, mais permissivo." : "Quanto maior, mais permissivo."} ${c.exclusivo ? "A aprovação começa no próprio valor." : "Até o valor, é liberado sem aprovação."}`}</small></div>
          </div>
          {papeis.map((p) => {
            const k = chaveLinha(c.chave, p);
            const f = faixas[k] ?? { livre: "", teto: "" };
            const legado = legadoDoSlot(tipo, p, c);
            const erro = erros[k];
            return (
              <div className="lim-faixa" key={k} data-testid={`lim-linha-${c.chave}-${p}`}>
                {papeis.length > 1 && <div className="lim-papel">{PAPEL_TEXTO[p]}</div>}
                {c.tipo === "booleano" ? (
                  <Field label="Permitido?" error={erro}>
                    <Select value={f.livre || f.teto ? `${Number(f.livre || 0)}/${Number(f.teto || f.livre || 0)}` : ""} options={SIM_NAO} data-testid={`lim-simnao-${c.chave}-${p}`}
                      onChange={(e) => alterar(k, { livre: e.target.value.split("/")[0] ?? "", teto: e.target.value.split("/")[1] ?? "" })} />
                  </Field>
                ) : c.tipo === "conjunto" ? (
                  <Conjunto chave={c.chave} faixa={f} erro={erro} testid={`${c.chave}-${p}`} aoMudar={(x) => alterar(k, x)} />
                ) : c.unidade === MICRO_USD ? (
                  <Field label="Até (US$)" error={erro}>
                    <Input inputMode="decimal" value={f.livre} placeholder="sem limite" onChange={(e) => alterar(k, { livre: e.target.value, teto: e.target.value })} data-testid={`lim-livre-${c.chave}-${p}`} />
                  </Field>
                ) : (<>
                <Field label={`Livre até (${c.unidade})`} error={erro}>
                  <Input inputMode="decimal" value={legado ? (legados.get(k)?.livre_ate ?? "") : f.livre} disabled={!!legado} placeholder="sem limite" onChange={(e) => alterar(k, { livre: e.target.value })} data-testid={`lim-livre-${c.chave}-${p}`} />
                </Field>
                <Field label={`Teto, com aprovação até (${c.unidade})`}>
                  <Input inputMode="decimal" value={legado ? (legados.get(k)?.teto ?? "") : f.teto} disabled={!!legado} placeholder="sem teto" onChange={(e) => alterar(k, { teto: e.target.value })} data-testid={`lim-teto-${c.chave}-${p}`} />
                </Field>
                </>)}
                {legado && <small className="muted lim-legado" data-testid={`lim-legado-${c.chave}-${p}`}>{legado} Altere na tela de origem: este limite é atualizado automaticamente.</small>}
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
      {pergunta.node}
    </section>
  );
}

/** Chave de conjunto (formas, tabelas): cada opção é «não», «livre» ou «com aprovação»; no piso de preço, uma tabela só. */
function Conjunto({ chave, faixa, erro, testid, aoMudar }: { chave: string; faixa: Faixa; erro?: string; testid: string; aoMudar: (f: Partial<Faixa>) => void }) {
  const formas = useFormas();
  const tabelas = useTabelas();
  const q = chave === "vendas.formas_pagamento" ? formas : tabelas;
  const itens = (q.data ?? []).map((x) => ({ id: x.id, nome: x.nome }));
  const ids = faixa.ids ?? [];
  const aprov = faixa.aprov ?? [];
  if (chave === PISO) {
    return (
      <Field label="Não vender abaixo da tabela" error={erro}>
        <Select value={ids[0] ?? ""} placeholder="Sem piso" options={itens.map((i) => ({ value: i.id, label: i.nome }))} data-testid={`lim-piso-${testid}`} onChange={(e) => aoMudar({ ids: e.target.value ? [e.target.value] : [] })} />
      </Field>
    );
  }
  const de = (id: string) => (ids.includes(id) ? "livre" : aprov.includes(id) ? "aprovacao" : "nao");
  const trocar = (id: string, v: string) => aoMudar({ ids: v === "livre" ? [...ids.filter((x) => x !== id), id] : ids.filter((x) => x !== id), aprov: v === "aprovacao" ? [...aprov.filter((x) => x !== id), id] : aprov.filter((x) => x !== id) });
  return (
    <Field label="Permitidas (nenhuma marcada = sem limite)" como="grupo" error={erro}>
      <div className="lim-conj" data-testid={`lim-conj-${testid}`}>
        {chave === "vendas.formas_pagamento" ? <ErroOpcoes q={formas} oque="as formas de pagamento" /> : <ErroOpcoes q={tabelas} oque="as tabelas de preço" />}
        {itens.map((i) => (
          <label key={i.id}>
            <span>{i.nome}</span>
            <Select value={de(i.id)} aria-label={i.nome} options={[{ value: "nao", label: "Não" }, { value: "livre", label: "Livre" }, { value: "aprovacao", label: "Com aprovação" }]} onChange={(e) => trocar(i.id, e.target.value)} />
          </label>
        ))}
      </div>
    </Field>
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
      <p className="muted">Regra aplicada a esta pessoa, a origem de cada número e o que seria aplicado antes do novo controle.</p>
      <ErroOpcoes q={lojas} oque="as lojas" />
      <Field label="Loja em que trabalha (opcional)">
        <Select value={loja} placeholder="Sem loja" onChange={(e) => setLoja(e.target.value)} options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} data-testid="lim-efetivo-loja" />
      </Field>
      {q.isPending ? <Spinner /> : !q.data ? <ErroCarregar q={q} oque="o limite efetivo" /> : q.data.linhas.map((l) => (
        <div className="lim-ef-linha" key={l.chave} data-testid={`lim-efetivo-${l.chave}`}>
          <div className="lim-nome">
            <b>{l.nome}</b> <small className="muted mono">{l.chave}</small>
            {l.permitidos || l.com_aprovacao || l.restrito ? <small className="muted">{l.restrito ? `Restrito: ${l.permitidos?.length ?? 0} livre(s), ${l.com_aprovacao?.length ?? 0} com aprovação` : "Sem limite"}</small> : null}
            <div><small className="muted">Livre: {fonteTexto(l.fonte_livre)} · Teto: {fonteTexto(l.fonte_teto)}{l.cortado_por ? ` · cortado por ${fonteTexto(l.cortado_por)}` : ""}</small></div>
          </div>
          <div className="ap-chips">
            <span className={`ap-chip ${l.em_vigor ? "ok" : ""}`} data-testid={`lim-efetivo-${l.chave}-vigor`}>{l.em_vigor ? "Aplica-se o novo" : "Aplica-se o atual"}</span>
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
