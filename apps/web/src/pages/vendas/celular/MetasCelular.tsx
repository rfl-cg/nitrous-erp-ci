// Metas de vendas no celular (tela do gestor, CEL-08): filtros de mês e loja, cópia do mês anterior, lista por loja e folha de edição.
import { CopySimple, PencilSimple, Plus, Target, Trash } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { mesAnterior } from "../../../lib/datas";
import { brl } from "../../../lib/format";
import { useFuncionariosOpcoes, useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { useCan } from "../../../lib/session";
import { Folha } from "../../../ui/celular/Folha";
import { ListaCelular } from "../../../ui/celular/ListaCelular";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, Input, Select } from "../../../ui/ui";
import { mesAtualMeta, mesRotuloMeta, useAcoesMetasVenda, useMetasVendaQuery } from "../metas-regras";
import "./pos-venda-celular.css";

export function MetasCelular() {
  const can = useCan();
  const nav = useNavigate();
  const [mes, setMes] = useEstadoDaTela("metas:mes", mesAtualMeta);
  const [loja, setLoja] = useEstadoDaTela("metas:loja", "");
  const lojas = useLojas();
  const funcs = useFuncionariosOpcoes();
  const editar = can("vendas.metas.editar");
  const mesOk = /^\d{4}-\d{2}$/.test(mes);
  const lista = useMetasVendaQuery(mes, loja, mesOk);
  const { edit, setEdit, erros, abrirNova, abrirEdicao, executar, ocupado, copiar, excluir, node } = useAcoesMetasVenda(mes, loja, lojas.data?.length === 1 ? lojas.data[0].id : "");
  const itens = lista.data ?? [];

  return (
    <div className="c8-cel" data-testid="aba-metas">
      <Tela
        nome="metas-venda"
        topo={
          <Topo
            titulo="Metas de vendas"
            subtitulo={mesOk ? mesRotuloMeta(mes) : undefined}
            aoVoltar={() =>
              // sem acesso às configurações, «Situações» não abriria: volta para Vendas
              void nav(can("vendas.auxiliares.ver") ? { to: "/vendas/auxiliares", search: { aba: "situacoes" } as never, replace: true } : { to: "/vendas", replace: true })
            }
          />
        }
      >
        {!edit && <ErroApoio consultas={[[lojas, OQUE.lojas], [funcs, OQUE.vendedores]]} />}

        <div className="c8-bloco">
          <div className="c8-par">
            <Field label="Mês">
              <Input type="month" value={mes} onChange={(e) => setMes(e.target.value)} aria-label="Mês das metas" data-testid="meta-mes" />
            </Field>
            <Field label="Loja">
              <Select value={loja} onChange={(e) => setLoja(e.target.value)} placeholder="Todas as lojas" options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aria-label="Filtrar por loja" />
            </Field>
          </div>
          {editar && (
            <div className="c8-linha-acoes">
              <Button type="button" className="cel-bt primary largo" onClick={abrirNova} data-testid="nova-meta">
                <Plus aria-hidden="true" />
                Nova meta
              </Button>
              {mesOk && (
                <Button type="button" className="cel-bt largo" onClick={() => void copiar()} data-testid="copiar-metas">
                  <CopySimple aria-hidden="true" />
                  Copiar de {mesRotuloMeta(mesAnterior(mes))}
                </Button>
              )}
            </div>
          )}
        </div>

        {!mesOk ? (
          <Empty icon={<Target />} title="Selecione um mês" text="Informe o mês das metas." />
        ) : (
          <ListaCelular
            consulta={lista}
            oque="as metas"
            rotulo="Metas de vendas"
            itens={itens}
            chave={(m) => m.id}
            vazio={
              <Empty
                icon={<Target />}
                title={`Sem metas em ${mesRotuloMeta(mes)}`}
                text={editar ? "Cadastre a meta de cada loja, ou copie as do mês anterior." : "Ainda não há metas neste mês."}
              />
            }
            linha={(m) => (
              <li className="c8-item-cartao" data-testid="linha-meta">
                <div className="c8-item-topo">
                  <div className="c8-item-info">
                    <strong>{m.vendedor_id ? m.vendedor_nome : "Toda a loja"}</strong>
                    <small>{m.loja_nome}</small>
                  </div>
                  <div className="c8-item-fim">
                    <span className="c8-item-valor">{brl(m.valor)}</span>
                  </div>
                </div>
                {editar && (
                  <div className="c8-item-rodape">
                    <button
                      type="button"
                      className="btn ghost"
                      aria-label={`Editar meta de ${m.loja_nome}${m.vendedor_id ? ` / ${m.vendedor_nome}` : ""}`}
                      onClick={() => abrirEdicao(m)}
                    >
                      <PencilSimple className="ic" aria-hidden="true" />
                      Editar
                    </button>
                    <button
                      type="button"
                      className="btn ghost"
                      aria-label={`Excluir meta de ${m.loja_nome}${m.vendedor_id ? ` / ${m.vendedor_nome}` : ""}`}
                      onClick={() => void excluir(m)}
                    >
                      <Trash className="ic" aria-hidden="true" />
                      Excluir
                    </button>
                  </div>
                )}
              </li>
            )}
          />
        )}
      </Tela>

      <Folha
        aberta={Boolean(edit)}
        onFechar={() => setEdit(null)}
        titulo={edit?.id ? "Editar meta" : "Nova meta"}
        rodape={
          <>
            <Button type="button" className="cel-bt alto" onClick={() => setEdit(null)}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" carregando={ocupado} onClick={executar} data-testid="salvar-meta">
              Salvar
            </Button>
          </>
        }
      >
        {edit && (
          <div className="c8-pilha">
            <ErroApoio consultas={[[lojas, OQUE.lojas], [funcs, OQUE.vendedores]]} />
            <Field label="Mês" req error={erros.mes}>
              <Input type="month" value={edit.mes} onChange={(e) => setEdit({ ...edit, mes: e.target.value })} aria-label="Mês da meta" />
            </Field>
            <Field label="Valor da meta" req error={erros.valor} hint="Faturamento do mês, em reais">
              <Input kind="moeda" value={edit.valor} onChange={(e) => setEdit({ ...edit, valor: e.target.value })} aria-label="Valor da meta" placeholder="0,00" />
            </Field>
            <Field label="Loja" req error={erros.loja_id}>
              <Select value={edit.loja_id} onChange={(e) => setEdit({ ...edit, loja_id: e.target.value })} placeholder="Selecione a loja" options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aria-label="Loja da meta" />
            </Field>
            <Field label="Vendedor" error={erros.vendedor_id} hint="Vazio = meta da loja inteira">
              <SelectBusca value={edit.vendedor_id} onChange={(e) => setEdit({ ...edit, vendedor_id: e.target.value })} placeholder="Toda a loja" options={funcs.data ?? []} aria-label="Vendedor da meta" />
            </Field>
          </div>
        )}
      </Folha>
      {node}
    </div>
  );
}
