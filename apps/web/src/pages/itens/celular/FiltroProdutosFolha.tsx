// CEL-09A: folha de filtros completa da lista de produtos no celular (mesmos filtros de ItensLista.tsx).
import type { Schemas } from "@nitrous/api-client";
import { useEffect, useId, useState } from "react";
import { FolhaDeFiltros } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { FornecedorFiltro } from "../../../ui/FornecedorFiltro";
import { opcoesCampoExtra, ValorCampoExtra } from "../../cadastros/FiltroCampoExtra";
import { nomeGrupo } from "../comum";
import { lerCamposExtrasFiltro, VAZIO_FILTROS_ITENS, type FiltrosItens } from "../itens-lista-dados";

export type OrdemListaProdutos = { campo: string; ordem: "asc" | "desc" };

const SITUACOES = [
  { valor: "", rotulo: "Todas" },
  { valor: "zerado", rotulo: "Esgotados" },
  { valor: "abaixo_minimo", rotulo: "Abaixo do mínimo" },
  { valor: "acima_maximo", rotulo: "Acima do máximo" },
  { valor: "negativo", rotulo: "Negativo" },
] as const;

const ORDENS = [
  { valor: "nome:asc", rotulo: "Nome (A–Z)" },
  { valor: "nome:desc", rotulo: "Nome (Z–A)" },
  { valor: "codigo:asc", rotulo: "Código" },
  { valor: "valor:asc", rotulo: "Menor preço" },
  { valor: "valor:desc", rotulo: "Maior preço" },
  { valor: "estoque:asc", rotulo: "Menor estoque" },
  { valor: "estoque:desc", rotulo: "Maior estoque" },
  { valor: "criado_em:desc", rotulo: "Mais recentes" },
  { valor: "grupo:asc", rotulo: "Grupo (A–Z)" },
] as const;

export function FiltroProdutosFolha({
  aberta,
  filtros,
  ordem,
  mostrarOrdem,
  lojas,
  grupos,
  tags,
  extras,
  localizar,
  onFechar,
  onAplicar,
}: {
  aberta: boolean;
  filtros: FiltrosItens;
  ordem: OrdemListaProdutos;
  mostrarOrdem: boolean;
  lojas: readonly Schemas["Loja"][];
  grupos: readonly Schemas["GrupoProduto"][];
  tags: readonly { id: string; nome: string }[];
  extras: readonly Schemas["CampoExtra"][];
  localizar: boolean;
  onFechar: () => void;
  onAplicar: (f: FiltrosItens, ordem: OrdemListaProdutos) => void;
}) {
  const [rascunho, setRascunho] = useState<FiltrosItens>(filtros);
  const [ordemRasc, setOrdemRasc] = useState<OrdemListaProdutos>(ordem);
  const uid = useId();

  useEffect(() => {
    if (aberta) {
      setRascunho(filtros);
      setOrdemRasc(ordem);
    }
  }, [aberta, filtros, ordem]);

  const marca = extras.find((c) => /marca/i.test(c.nome));
  const outrosExtras = extras.filter((c) => c !== marca);
  const porCampo = lerCamposExtrasFiltro(rascunho.campos_extras);

  const atualizarExtra = (id: string, val: string) => {
    const prox = { ...porCampo, [id]: val.trim() };
    const cheios = Object.entries(prox).filter(([, v]) => v);
    setRascunho((r) => ({ ...r, campos_extras: cheios.length ? JSON.stringify(Object.fromEntries(cheios)) : "" }));
  };

  const limpar = () => {
    const limpo: FiltrosItens = { ...VAZIO_FILTROS_ITENS, q: rascunho.q };
    onAplicar(limpo, { campo: "nome", ordem: "asc" });
    onFechar();
  };

  const aplicar = () => {
    onAplicar(rascunho, ordemRasc);
    onFechar();
  };

  return (
    <FolhaDeFiltros aberta={aberta} titulo="Filtrar produtos" onFechar={onFechar} onLimpar={limpar} onAplicar={aplicar}>
      <div className="it-filtros">
        <div className="it-filtro-bloco">
          <span>Situação do estoque</span>
          <Pilulas
            rotulo="Situação do estoque"
            valor={rascunho.situacao_estoque as (typeof SITUACOES)[number]["valor"]}
            opcoes={SITUACOES}
            aoEscolher={(v) => setRascunho((r) => ({ ...r, situacao_estoque: v }))}
          />
        </div>

        <div className="it-filtro-bloco">
          <label htmlFor={`${uid}-ativo`}>Situação do cadastro</label>
          <select id={`${uid}-ativo`} value={rascunho.ativo} onChange={(e) => setRascunho((r) => ({ ...r, ativo: e.target.value }))}>
            <option value="">Ativos e inativos</option>
            <option value="true">Somente ativos</option>
            <option value="false">Somente inativos</option>
          </select>
        </div>

        {mostrarOrdem && (
          <div className="it-filtro-bloco">
            <label htmlFor={`${uid}-ordem`}>Ordenar por</label>
            <select
              id={`${uid}-ordem`}
              value={`${ordemRasc.campo}:${ordemRasc.ordem}`}
              onChange={(e) => {
                const [campo, ord] = e.target.value.split(":");
                setOrdemRasc({ campo, ordem: ord === "desc" ? "desc" : "asc" });
              }}
            >
              {[...ORDENS, ...(localizar ? [{ valor: "localizacao:asc", rotulo: "Localização no estoque" }] : [])].map((o) => (
                <option key={o.valor} value={o.valor}>
                  {o.rotulo}
                </option>
              ))}
            </select>
          </div>
        )}

        {lojas.length > 1 && (
          <div className="it-filtro-bloco">
            <label htmlFor={`${uid}-loja`}>Loja</label>
            <select id={`${uid}-loja`} value={rascunho.loja_id} onChange={(e) => setRascunho((r) => ({ ...r, loja_id: e.target.value }))}>
              <option value="">Loja atual</option>
              <option value="todas">Todas as lojas</option>
              {lojas.map((l) => (
                <option key={l.id} value={l.id}>
                  {l.nome}
                </option>
              ))}
            </select>
          </div>
        )}

        <div className="it-filtro-bloco">
          <label htmlFor={`${uid}-grupo`}>Grupo</label>
          <select id={`${uid}-grupo`} value={rascunho.grupo_id} onChange={(e) => setRascunho((r) => ({ ...r, grupo_id: e.target.value }))}>
            <option value="">Todos os grupos</option>
            <option value="sem">Sem grupo</option>
            {grupos.map((g) => (
              <option key={g.id} value={g.id}>
                {nomeGrupo(g)}
              </option>
            ))}
          </select>
        </div>

        {tags.length > 0 && (
          <div className="it-filtro-bloco">
            <label htmlFor={`${uid}-tag`}>Tag</label>
            <select id={`${uid}-tag`} value={rascunho.tag_id} onChange={(e) => setRascunho((r) => ({ ...r, tag_id: e.target.value }))}>
              <option value="">Todas as tags</option>
              {tags.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.nome}
                </option>
              ))}
            </select>
          </div>
        )}

        <div className="it-filtro-bloco">
          <span>Fornecedor</span>
          <FornecedorFiltro
            valor={rascunho.fornecedor_id}
            nome={rascunho.fornecedor_nome}
            aoEscolher={(p) => setRascunho((r) => ({ ...r, fornecedor_id: p.id, fornecedor_nome: p.nome }))}
            aoLimpar={() => setRascunho((r) => ({ ...r, fornecedor_id: "", fornecedor_nome: "" }))}
          />
        </div>

        {localizar && (
          <div className="it-filtro-bloco">
            <label htmlFor={`${uid}-loc`}>Localização no estoque</label>
            <input
              id={`${uid}-loc`}
              type="text"
              placeholder="Ex.: Corredor A, prateleira 2"
              value={rascunho.localizacao}
              onChange={(e) => setRascunho((r) => ({ ...r, localizacao: e.target.value }))}
            />
          </div>
        )}

        {marca && (
          <div className="it-filtro-bloco">
            <label htmlFor={`${uid}-marca`}>{marca.nome}</label>
            {opcoesCampoExtra(marca) ? (
              <select
                id={`${uid}-marca`}
                value={rascunho.campo_extra_valor}
                onChange={(e) => setRascunho((r) => ({ ...r, campo_extra_id: e.target.value ? marca.id : "", campo_extra_valor: e.target.value }))}
              >
                <option value="">Todos</option>
                {opcoesCampoExtra(marca)!.map((o) => (
                  <option key={o.value} value={o.value}>
                    {o.label}
                  </option>
                ))}
              </select>
            ) : (
              <input
                id={`${uid}-marca`}
                type="text"
                value={rascunho.campo_extra_valor}
                onChange={(e) => setRascunho((r) => ({ ...r, campo_extra_id: e.target.value.trim() ? marca.id : "", campo_extra_valor: e.target.value }))}
              />
            )}
          </div>
        )}

        {outrosExtras.map((c) => (
          <div key={c.id} className="it-filtro-bloco">
            <span>{c.nome}</span>
            <ValorCampoExtra campo={c} data valor={porCampo[c.id] ?? ""} onChange={(v) => atualizarExtra(c.id, v)} rotulo={c.nome} />
          </div>
        ))}
      </div>
    </FolhaDeFiltros>
  );
}
