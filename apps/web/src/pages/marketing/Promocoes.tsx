import { type Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { novoId } from "../../lib/id";
import { api, useCan } from "../../lib/session";
import { Field, Input, InputInteiro, Select, useToast } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { UFS } from "../cadastros/comum";
import { useGrupos } from "../itens/comum";
import { useEtiquetas, useTagsProduto } from "./Etiquetas";
import { Campanhas } from "./Campanhas";
import "./marketing.css";
import { nomeDoMes } from "../../lib/datas";
import { useLojas } from "../../lib/listas-apoio";
import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { BotoesPagina } from "../../ui/Paginacao";

type Condicao = Schemas["CondicaoPublicoMarketing"];
const tipos: { value: Condicao["tipo"]; label: string }[] = [
  { value: "inativos", label: "Clientes inativos (N-03)" },
  { value: "produto", label: "Compraram produto" },
  { value: "grupo", label: "Compraram grupo de produtos" },
  { value: "tag_produto", label: "Compraram produtos com a tag" },
  { value: "aniversario", label: "Aniversariantes do mês" },
  { value: "cidade", label: "Cidade / UF" },
  { value: "etiqueta", label: "Etiquetas" },
  { value: "loja", label: "Loja da última compra" },
];
const base = "/marketing/publicos";
const opcoes = (itens: { id: string; nome: string }[] = []) => itens.map(({ id, nome }) => ({ value: id, label: nome }));
const completa = (c: Condicao) => {
  switch (c.tipo) {
    case "inativos": return !!c.dias && c.dias <= 3650;
    case "produto": case "grupo": case "tag_produto": return !!c.id && !!c.meses && c.meses <= 120;
    case "cidade": return !!(c.cidade?.trim() || c.uf);
    case "etiqueta": case "loja": case "lote": return !!c.id;
    case "aniversario": return true;
  }
};

function CondicaoEditor({ valor, mudar }: { valor: Condicao; mudar: (valor: Condicao) => void }) {
  const [busca, setBusca] = useState("");
  const produtos = useQuery({
    queryKey: ["mk-produtos", busca, valor.id], enabled: valor.tipo === "produto",
    queryFn: async () => {
      if (!busca && valor.id) {
        const item = await api.call(api.client.GET("/produtos/{id}", { params: { path: { id: valor.id } } }));
        return [item];
      }
      const r = await api.call(api.client.GET("/produtos", { params: { query: { q: busca, per_page: 30 } } }));
      return r.items ?? [];
    },
  });
  const etiquetas = useEtiquetas(valor.tipo === "etiqueta", busca);
  const tagsProduto = useTagsProduto(valor.tipo === "tag_produto");
  return <div className="mk-fields">
    {valor.tipo === "inativos" && <Field label="Dias sem comprar">
      <InputInteiro min={1} max={3650} value={valor.dias || null} onChange={(n) => mudar({ ...valor, dias: n ?? 0 })} />
    </Field>}
    {valor.tipo === "cidade" && <>
      <Field label="Cidade"><Input maxLength={100} value={valor.cidade ?? ""} onChange={(e) => mudar({ ...valor, cidade: e.target.value })} /></Field>
      <Field label="UF"><Select value={valor.uf ?? ""} onChange={(e) => mudar({ ...valor, uf: e.target.value })} placeholder="Todas"
        options={UFS.map((u) => ({ value: u, label: u }))} /></Field>
    </>}
    {valor.tipo === "aniversario" && <Field label="Mês">
      <Select value={String(valor.mes ?? "")} onChange={(e) => mudar({ ...valor, mes: Number(e.target.value) })} placeholder="Mês atual"
        options={Array.from({ length: 12 }, (_, i) => ({
          value: String(i + 1), label: nomeDoMes(i),
        }))} />
    </Field>}
    {valor.tipo === "produto" && <>
      <Field label="Buscar produto"><Input value={busca} onChange={(e) => setBusca(e.target.value)} /></Field>
      <Referencia label="Produto" itens={produtos.data} valor={valor} mudar={mudar} />
      <ErroOpcoes q={produtos} oque={OQUE.produtos} compacto />
    </>}
    {valor.tipo === "grupo" && <CondicaoGrupo valor={valor} mudar={mudar} />}
    {valor.tipo === "tag_produto" && <>
      <Referencia label="Tag do produto" itens={tagsProduto.data?.items} valor={valor} mudar={mudar} />
      <ErroOpcoes q={tagsProduto} oque={OQUE.tagsProduto} compacto />
    </>}
    {(valor.tipo === "produto" || valor.tipo === "grupo" || valor.tipo === "tag_produto") && <Field label="Comprou nos últimos meses">
      <InputInteiro min={1} max={120} value={valor.meses || null} onChange={(n) => mudar({ ...valor, meses: n ?? 0 })} />
    </Field>}
    {valor.tipo === "etiqueta" && <>
      <Field label="Buscar etiqueta"><Input value={busca} onChange={(e) => setBusca(e.target.value)} /></Field>
      <Referencia label="Etiqueta" itens={etiquetas.data?.items} valor={valor} mudar={mudar} />
      <ErroOpcoes q={etiquetas} oque={OQUE.etiquetas} compacto />
    </>}
    {valor.tipo === "loja" && <CondicaoLoja valor={valor} mudar={mudar} />}
  </div>;
}

type EdicaoCondicao = { valor: Condicao; mudar: (valor: Condicao) => void };
function Referencia({ label, itens, valor, mudar }: EdicaoCondicao & { label: string; itens?: { id: string; nome: string }[] }) {
  return <Field label={label}><Select value={valor.id ?? ""} onChange={(e) => mudar({ ...valor, id: e.target.value || undefined })}
    placeholder="Selecione" options={opcoes(itens)} /></Field>;
}

function CondicaoGrupo(props: EdicaoCondicao) {
  const grupos = useGrupos();
  return <><Referencia label="Grupo de produtos" itens={grupos.data} {...props} /><ErroOpcoes q={grupos} oque={OQUE.grupos} compacto /></>;
}

function CondicaoLoja(props: EdicaoCondicao) {
  const lojas = useLojas();
  return <><Referencia label="Loja" itens={lojas.data} {...props} /><ErroOpcoes q={lojas} oque={OQUE.lojas} compacto /></>;
}

export function Promocoes() {
  return <section className="mk-page"><Campanhas Publico={PublicoEditor} /></section>;
}

type Criterios = Schemas["CondicoesPublicoMarketing"];
function PublicoEditor({ inicial, selecionar, atualizar }: { inicial?: Criterios; selecionar?: (p: Criterios) => void; atualizar?: (p: Criterios) => void }) {
  const pode = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const [condicoes, setCondicoes] = useState<{ chave: string; valor: Condicao }[]>(() => (inicial?.condicoes ?? []).map((valor) => ({ chave: novoId(), valor })));
  const [combinar, setCombinar] = useState<"e" | "ou">(inicial?.combinar ?? "e");
  const [tipo, setTipo] = useState<Condicao["tipo"] | "">("");
  const [nome, setNome] = useState("");
  const [busca, setBusca] = useState("");
  const [amostra, setAmostra] = useState(false);
  const valores = condicoes.map(({ valor }) => valor);
  const pronto = valores.every(completa);
  const json = JSON.stringify({ condicoes: valores, combinar });
  const criterios = useDebouncedValor(json, 250);
  const [pagina, setPagina] = usePaginaQueReinicia(criterios); // volta à 1 junto com a busca atrasada, sem consulta com a página velha
  useEffect(() => { atualizar?.(JSON.parse(json) as Criterios); }, [json, atualizar]);
  const lista = useQuery({
    queryKey: ["mk-publicos", busca],
    queryFn: () => api.call(api.client.GET(base, { params: { query: { q: busca, per_page: 100 } } })),
  });
  const contagem = useQuery({
    queryKey: ["mk-contagem", criterios, pagina], enabled: pronto && criterios === json, retry: false,
    queryFn: ({ signal }) => api.call(api.client.POST("/marketing/publicos/contar", {
      params: { query: { page: pagina, per_page: 20 } }, body: JSON.parse(criterios) as Schemas["CondicoesPublicoMarketing"], signal,
    })),
  });
  const salvar = useMutation({
    mutationFn: () => api.call(api.client.POST(base, { body: { nome, combinar, condicoes: valores } })),
    onSuccess: () => {
      setNome("");
      void qc.invalidateQueries({ queryKey: ["mk-publicos"] });
      toast("Público salvo.", "ok");
    },
    onError: (erro) => toast(erro.message, "erro"),
  });
  const dados = pronto && json === criterios ? contagem.data : undefined;
  function adicionar() {
    if (!tipo) return;
    const padroes = { inativos: { dias: 60 }, produto: { meses: 12 }, grupo: { meses: 12 }, tag_produto: { meses: 12 } };
    const valor = { tipo, ...padroes[tipo as keyof typeof padroes] };
    setCondicoes([...condicoes, { chave: novoId(), valor }]);
    setTipo("");
  }

  return <section>
    <div className="mk-publico-grid">
      <section className="mk-panel">
        <h2>Público</h2>
        <p>Todos os clientes com consentimento, aplicadas as condições abaixo.</p>
        <div className="mk-fields">
          <Field label="Buscar público salvo"><Input value={busca} onChange={(e) => setBusca(e.target.value)} /></Field>
          <Field label="Carregar público salvo"><Select value="" placeholder="Selecione" options={opcoes(lista.data?.items)}
            onChange={(e) => {
              const p = lista.data?.items?.find((i) => i.id === e.target.value);
              if (p) {
                setCombinar(p.combinar);
                setCondicoes(p.condicoes.map((valor) => ({ valor, chave: novoId() })));
              }
            }} /></Field>
        </div>
        {estadoDaLista(lista, false) === "erro" && <ErroCarregar q={lista} oque="os públicos salvos" />}
        <AvisoAtualizar q={lista} />
        <Field label="Combinação"><Select value={combinar} onChange={(e) => setCombinar(e.target.value === "ou" ? "ou" : "e")}
          options={[{ value: "e", label: "Todas as condições (E)" }, { value: "ou", label: "Qualquer uma (OU)" }]} /></Field>
        {condicoes.map(({ chave, valor }) => <fieldset className="mk-panel" key={chave}>
          <legend>{tipos.find((t) => t.value === valor.tipo)?.label}</legend>
          <CondicaoEditor valor={valor} mudar={(novo) => setCondicoes(condicoes.map((c) => c.chave === chave ? { chave, valor: novo } : c))} />
          <button className="btn ghost" onClick={() => setCondicoes(condicoes.filter((c) => c.chave !== chave))}>Remover condição</button>
        </fieldset>)}
        <div className="mk-fields">
          <Field label="Tipo de condição"><Select value={tipo} placeholder="Selecione" options={tipos}
            onChange={(e) => setTipo(e.target.value as typeof tipo)} /></Field>
          <button className="btn" onClick={adicionar} disabled={!tipo || condicoes.length >= 20}>Adicionar condição</button>
        </div>
        {pode("marketing.promocoes.editar") && <form className="mk-fields" onSubmit={(e) => { e.preventDefault(); salvar.mutate(); }}>
          <Field label="Nome do público"><Input value={nome} maxLength={100} onChange={(e) => setNome(e.target.value)} /></Field>
          <button className="btn primary" disabled={!nome.trim() || !pronto || salvar.isPending}>Salvar como público</button>
        </form>}
      </section>
      <section className="mk-panel" aria-busy={pronto && !dados && !contagem.isError}>
        <h2>Quem vai receber</h2>
        {!pronto ? <p>Complete as condições para calcular o público.</p> :
          estadoDaLista(contagem, false) === "erro" ? <ErroCarregar q={contagem} oque="o público" /> :
            !dados ? <p>Calculando público…</p> : <>
              <dl className="mk-contagem" aria-live="polite">
                <div><dt>Clientes que atendem às condições</dt><dd>{dados.atendem}</dd></div>
                <div><dt>Com e-mail válido</dt><dd>{dados.com_email}</dd></div>
                <div><dt>Com consentimento ativo</dt><dd>{dados.com_consentimento}</dd></div>
                <div><dt>Fora da lista de bloqueio</dt><dd>{dados.fora_do_bloqueio}</dd></div>
              </dl>
              {(dados.bloqueados > 0 || dados.duplicados > 0) && <p>{dados.bloqueados} bloqueados · {dados.duplicados} duplicados</p>}
              {dados.fora_do_bloqueio > 0 && <button className="btn" aria-expanded={amostra} onClick={() => setAmostra(!amostra)}>{amostra ? "Ocultar destinatários" : `Ver os ${dados.fora_do_bloqueio} destinatários`}</button>}
              {amostra && <><ul className="mk-list">{dados.amostra.items?.map((c) => <li key={c.id}><strong>{c.nome}</strong>{c.email}</li>)}</ul>
                {dados.amostra.total > dados.amostra.per_page && <div className="mk-fields">
                  <BotoesPagina pagina={pagina} total={dados.amostra.total} tamanho={dados.amostra.per_page} paginar={setPagina} />
                </div>}
              </>}
            </>}
      </section>
    </div>
    {selecionar && <div className="mk-actions"><button className="btn primary" disabled={!pronto}
      onClick={() => selecionar({ condicoes: valores, combinar })}>Continuar para conteúdo</button></div>}
  </section>;
}
