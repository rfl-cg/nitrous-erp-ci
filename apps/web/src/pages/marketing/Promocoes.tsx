import { useQuery } from "@tanstack/react-query";
import { lazy, useState } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { api } from "../../lib/session";
import { Field, Input, InputInteiro, Select } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { UFS } from "../cadastros/comum";
import { useGrupos } from "../itens/comum";
import { useEtiquetas, useTagsProduto } from "./Etiquetas";
import { Campanhas } from "./Campanhas";
import { nomeDoMes } from "../../lib/datas";
import { useLojas } from "../../lib/listas-apoio";
import { BotoesPagina } from "../../ui/Paginacao";
import {
  bloqueadosEDuplicados,
  opcoesSelect,
  TIPOS_CONDICAO,
  usePublicoEditor,
  type CondicaoPublico,
  type CriteriosPublico,
} from "./publico-regras";
import "./marketing.css";

const PromocoesCelular = lazy(() => import("./celular/PromocoesCelular"));

export function CondicaoEditor({ valor, mudar, classe = "mk-fields" }: { valor: CondicaoPublico; mudar: (valor: CondicaoPublico) => void; classe?: string }) {
  const [busca, setBusca] = useState("");
  const produtos = useQuery({
    queryKey: ["mk-produtos", busca, valor.id],
    enabled: valor.tipo === "produto",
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
  return <div className={classe}>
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

type EdicaoCondicao = { valor: CondicaoPublico; mudar: (valor: CondicaoPublico) => void };
function Referencia({ label, itens, valor, mudar }: EdicaoCondicao & { label: string; itens?: { id: string; nome: string }[] }) {
  return <Field label={label}><Select value={valor.id ?? ""} onChange={(e) => mudar({ ...valor, id: e.target.value || undefined })}
    placeholder="Selecione" options={opcoesSelect(itens)} /></Field>;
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
  return (
    <VistaPorModo
      celular={<PromocoesCelular />}
      mesa={<section className="mk-page"><Campanhas Publico={PublicoEditor} /></section>}
    />
  );
}

function PublicoEditor({ inicial, selecionar, atualizar, chave = "mk-publico-lista" }: {
  inicial?: CriteriosPublico;
  selecionar?: (p: CriteriosPublico) => void;
  atualizar?: (p: CriteriosPublico) => void;
  chave?: string;
}) {
  const p = usePublicoEditor({ chave, inicial, atualizar });

  return <section>
    <div className="mk-publico-grid">
      <section className="mk-panel">
        <h2>Público</h2>
        <p>Todos os clientes com consentimento, aplicadas as condições abaixo.</p>
        <div className="mk-fields">
          <Field label="Buscar público salvo"><Input value={p.busca} onChange={(e) => p.setBusca(e.target.value)} /></Field>
          <Field label="Carregar público salvo"><Select value="" placeholder="Selecione" options={opcoesSelect(p.lista.data?.items)}
            onChange={(e) => p.carregarSalvo(e.target.value)} /></Field>
        </div>
        {estadoDaLista(p.lista, false) === "erro" && <ErroCarregar q={p.lista} oque="os públicos salvos" />}
        <AvisoAtualizar q={p.lista} />
        <Field label="Combinação"><Select value={p.combinar} onChange={(e) => p.setCombinar(e.target.value === "ou" ? "ou" : "e")}
          options={[{ value: "e", label: "Todas as condições (E)" }, { value: "ou", label: "Qualquer uma (OU)" }]} /></Field>
        {p.condicoes.map(({ chave: idChave, valor }) => <fieldset className="mk-panel" key={idChave}>
          <legend>{TIPOS_CONDICAO.find((t) => t.value === valor.tipo)?.label}</legend>
          <CondicaoEditor valor={valor} mudar={(novo) => p.alterar(idChave, novo)} />
          <button className="btn ghost" onClick={() => p.remover(idChave)}>Remover condição</button>
        </fieldset>)}
        <div className="mk-fields">
          <Field label="Tipo de condição"><Select value={p.tipo} placeholder="Selecione" options={TIPOS_CONDICAO}
            onChange={(e) => p.setTipo(e.target.value as typeof p.tipo)} /></Field>
          <button className="btn" onClick={p.adicionar} disabled={!p.tipo || p.condicoes.length >= 20}>Adicionar condição</button>
        </div>
        {p.pode("marketing.promocoes.editar") && <form className="mk-fields" onSubmit={(e) => { e.preventDefault(); void p.salvar(); }}>
          <Field label="Nome do público"><Input value={p.nome} maxLength={100} onChange={(e) => p.setNome(e.target.value)} /></Field>
          <button className="btn primary" disabled={!p.nome.trim() || !p.pronto || p.salvando}>Salvar como público</button>
        </form>}
      </section>
      <section className="mk-panel" aria-busy={p.pronto && !p.dados && !p.contagem.isError}>
        <h2>Destinatários</h2>
        {!p.pronto ? <p>Complete as condições para calcular o público.</p> :
          estadoDaLista(p.contagem, false) === "erro" ? <ErroCarregar q={p.contagem} oque="o público" /> :
            !p.dados ? <p>Calculando público…</p> : <>
              <dl className="mk-contagem" aria-live="polite">
                <div><dt>Clientes que atendem às condições</dt><dd>{p.dados.atendem}</dd></div>
                <div><dt>Com e-mail válido</dt><dd>{p.dados.com_email}</dd></div>
                <div><dt>Com consentimento ativo</dt><dd>{p.dados.com_consentimento}</dd></div>
                <div><dt>Fora da lista de bloqueio</dt><dd>{p.dados.fora_do_bloqueio}</dd></div>
              </dl>
              {(p.dados.bloqueados > 0 || p.dados.duplicados > 0) && <p>{bloqueadosEDuplicados(p.dados)}</p>}
              {p.dados.fora_do_bloqueio > 0 && <button className="btn" aria-expanded={p.amostra} onClick={p.alternarAmostra}>{p.amostra ? "Ocultar destinatários" : `Ver os ${p.dados.fora_do_bloqueio} destinatários`}</button>}
              {p.amostra && <><ul className="mk-list">{p.dados.amostra.items?.map((c) => <li key={c.id}><strong>{c.nome}</strong>{c.email}</li>)}</ul>
                {p.dados.amostra.total > p.dados.amostra.per_page && <div className="mk-fields">
                  <BotoesPagina pagina={p.pagina} total={p.dados.amostra.total} tamanho={p.dados.amostra.per_page} paginar={p.setPagina} />
                </div>}
              </>}
            </>}
      </section>
    </div>
    {selecionar && <div className="mk-actions"><button className="btn primary" disabled={!p.pronto}
      onClick={() => selecionar({ condicoes: p.valores, combinar: p.combinar })}>Continuar para conteúdo</button></div>}
  </section>;
}
