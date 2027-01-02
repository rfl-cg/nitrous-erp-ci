// Nota nova ou rascunho no celular (CEL-15A): as mesmas seções do computador (`../NotaForm`), uma parte à vista por vez, e os
// produtos em linhas que abrem a folha do item. Campos, cálculo, gravação e emissão são os do computador.
import { PencilSimple, Plus, SlidersHorizontal, Trash } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, type RefObject } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl } from "../../../lib/format";
import { useFormatosGerais } from "../../../lib/gerais";
import { useIrParaErro } from "../../../lib/ir-para-erro";
import { OQUE } from "../../../lib/nomes-apoio";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { Folha } from "../../../ui/celular/Folha";
import { FormularioPartes, type Parte } from "../../../ui/celular/FormularioPartes";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { comUnidade, juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Button, Field, Input, useConfirm } from "../../../ui/ui";
import { BuscaItem } from "../../estoque/comum";
import { fraseAmbiente, num } from "../comum";
import {
  campoRejeitado,
  ChavePagamento,
  JanelaTributacao,
  novaLinha,
  SecaoDestinatario,
  SecaoGerais,
  SecaoInformacoes,
  SecaoLocais,
  SecaoPagamento,
  SecaoTotais,
  SecaoTransporte,
  semFormulario,
  type NotaFormulario,
} from "../NotaForm";
import { AjusteTotalModal } from "../AjusteTotal";
import { decimalApi } from "../../../lib/numeros";
import "../../../ui/celular/lista.css";
import "./fiscal-celular.css";

/** Em que parte do formulário fica o campo recusado. */
const parteDoCampo = (campo: string) =>
  /^(destinatario|retirada|entrega|exportacao)/.test(campo)
    ? "destinatario"
    : /^itens/.test(campo)
      ? "produtos"
      : /^(transporte|retencoes)/.test(campo)
        ? "transporte"
        : /^pagamentos/.test(campo)
          ? "pagamento"
          : /^info/.test(campo)
            ? "totais"
            : "geral";

export default function NotaFormCelular({ f, liberar }: { f: NotaFormulario; liberar: RefObject<() => void> }) {
  const { modelo, id } = f;
  const k = `nota-form-cel:${modelo}:${id ?? "nova"}:`;
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const irParaErro = useIrParaErro();
  const [parte, setParte] = useEstadoDaTela(`${k}parte`, "geral");
  const [item, setItem] = useEstadoDaTela<string | null>(`${k}item`, null);
  // há o que perder quando a nota deixou de ser a de antes do primeiro toque
  const [antesDoToque, setAntesDoToque] = useEstadoDaTela<string | null>(`${k}antes`, null);
  const atual = JSON.stringify(f.entrada);
  const sujo = antesDoToque !== null && antesDoToque !== atual;
  const marcar = () => {
    if (antesDoToque === null && f.carregado) setAntesDoToque(atual);
  };
  const saida = useSaidaSegura(sujo);
  liberar.current = saida.liberar;

  // campo recusado pelo servidor ou apontado pela conferência: abre a parte (e o item) onde ele está
  const [tratados, setTratados] = useEstadoDaTela<Record<string, string> | null>(`${k}tratados`, null);
  const { erros, linhas, setEditando } = f;
  useEffect(() => {
    if (erros === tratados) return;
    const primeiro = Object.keys(erros)[0];
    // corrigir um campo só tira o erro dele: quem está preenchendo fica onde está
    const soSaiu = !!tratados && Object.entries(erros).every(([campo, texto]) => tratados[campo] === texto);
    setTratados(erros);
    if (!primeiro || soSaiu) return;
    setParte(parteDoCampo(primeiro));
    const noItem = primeiro.match(/^itens\[(\d+)\]\.(\w+)/);
    if (noItem) {
      const chave = linhas[Number(noItem[1])]?.key ?? null;
      if (["descricao", "quantidade", "valor_unit"].includes(noItem[2])) setItem(chave);
      else setEditando(chave);
    }
    requestAnimationFrame(() => irParaErro());
  }, [erros, tratados, linhas, setEditando, setItem, setParte, setTratados, irParaErro]);

  const antes = semFormulario(f);
  if (antes) return antes;

  const { M, can, naturezas, config, formas, recursos, naturezaId, devolucaoVinculada, salvar, salvando, t, ajustando, setAjustando, ajustarTotal } = f;
  const emite = can("fiscal.notas.emitir");
  const emitir = async () => {
    // o rascunho guarda o ambiente dele; a nota nova nasce no ambiente configurado na loja
    const ambiente = f.existente.data?.ambiente ?? (modelo === 65 ? config.data?.nfce.ambiente : config.data?.nfe.ambiente);
    if (!(await confirm("Emitir a nota?", `${fraseAmbiente(ambiente)} A nota é salva, assinada e enviada à Sefaz.`, id ? "Atualizar e emitir" : "Cadastrar e emitir", false, "Cancelar", true))) return;
    await salvar(true);
  };
  const falta = !naturezaId
    ? { texto: "Selecione a natureza", parte: "geral", ir: () => document.querySelector<HTMLElement>('[data-testid="natureza"]')?.focus() }
    : linhas.length === 0
      ? { texto: "Adicione um produto", parte: "produtos", ir: () => document.querySelector(".fis-cel-adicionar")?.scrollIntoView({ block: "center" }) }
      : null;
  const comErro = new Set<string>(Object.keys(erros).map(parteDoCampo));
  const partes: Parte[] = ([
    {
      id: "geral",
      titulo: "Geral",
      conteudo: (
        <>
          <ErroApoio consultas={[[naturezas, OQUE.naturezasOperacao], [config, OQUE.configFiscal], [formas, OQUE.formas], [recursos, "os recursos da NF-e"]]} />
          <SecaoGerais f={f} />
        </>
      ),
    },
    {
      id: "destinatario",
      titulo: "Destinatário",
      conteudo: (
        <>
          <SecaoDestinatario f={f} />
          <SecaoLocais f={f} />
        </>
      ),
    },
    { id: "produtos", titulo: `Produtos (${linhas.length})`, conteudo: <Produtos f={f} item={item} setItem={setItem} /> },
    { id: "transporte", titulo: "Transporte", conteudo: <SecaoTransporte f={f} comChavePagamento={false} /> },
    {
      id: "pagamento",
      titulo: "Pagamento",
      conteudo: (
        <>
          {modelo === 55 && !devolucaoVinculada && (
            <section className="fsec">
              <ChavePagamento f={f} />
            </section>
          )}
          <SecaoPagamento f={f} />
        </>
      ),
    },
    {
      id: "totais",
      titulo: "Totais",
      conteudo: (
        <>
          <SecaoTotais f={f} />
          <SecaoInformacoes f={f} />
        </>
      ),
    },
  ] as Parte[]).map((p) => ({ ...p, comErro: comErro.has(p.id) }));

  // nota rejeitada: o retorno da Sefaz fica no alto; a explicação sai daqui quando já está ao lado do campo apontado
  const n = f.existente.data;
  const recusada = n?.status === "rejeitada" ? n : undefined;
  const marcado = recusada && campoRejeitado(recusada);
  const rejeicao = recusada && (
    <div className="note warn fis-cel-rejeicao" data-testid="rejeicao-no-formulario">
      <div>
        <b>Nota rejeitada pela Sefaz</b>
        <span>{recusada.motivo}</span>
        {recusada.rejeicao && !(marcado && erros[marcado[0]]) && (
          <span>
            {recusada.rejeicao.causa} {recusada.rejeicao.correcao}
          </span>
        )}
      </div>
    </div>
  );

  return (
    <div className="fis-cel fis-cel-form" data-testid="nota-form-celular" onPointerDownCapture={marcar} onKeyDownCapture={marcar}>
      <FormularioPartes
        nome={`nota-form:${modelo}:${id ?? "nova"}`}
        titulo={id ? `Editar ${M.nome}` : `Nova ${M.nome}`}
        subtitulo={f.nat?.nome}
        aoVoltar={() => void (id ? nav({ to: `${M.rota}/$id`, params: { id } }) : nav({ to: M.rota }))}
        atual={parte}
        aoMudar={setParte}
        partes={partes}
        aviso={rejeicao}
        resumo={{ rotulo: `Total da ${M.nome}`, valor: brl(t?.total ?? 0) }}
        rotuloSalvar={emite ? (id ? "Atualizar e emitir" : "Cadastrar e emitir") : id ? "Atualizar" : "Cadastrar"}
        testidSalvar={emite ? "salvar-emitir-nota" : "salvar-nota"}
        aoSalvar={emite ? emitir : () => salvar()}
        secundaria={emite && !falta ? { rotulo: id ? "Atualizar" : "Cadastrar", aoTocar: () => void salvar(), testid: "salvar-nota", carregando: salvando } : undefined}
        salvando={salvando}
        rotuloSalvando={emite ? "Enviando…" : "Salvando…"}
        falta={falta}
      />
      {saida.node}
      {ajustando && <AjusteTotalModal totais={t} onFechar={() => setAjustando(false)} onAplicar={ajustarTotal} />}
      <JanelaTributacao f={f} comErros />
      {node}
    </div>
  );
}

/** Os produtos da nota: uma linha por item; tocar abre a folha com quantidade, preço, tributação e remoção. */
function Produtos({ f, item, setItem }: { f: NotaFormulario; item: string | null; setItem: (chave: string | null) => void }) {
  const fmt = useFormatosGerais();
  const { linhas, setLinhas, setL, calc, e, devolucaoVinculada, t, setEditando, setAjustando, naturezaId } = f;
  const i = linhas.findIndex((l) => l.key === item);
  const l = i >= 0 ? linhas[i] : null;
  const subtotal = (x: (typeof linhas)[number], n: number) => calc?.itens[n]?.subtotal ?? num(decimalApi(x.quantidade)) * num(decimalApi(x.valor_unit));
  const acrescentar = (nova: ReturnType<typeof novaLinha>, abrir: boolean) => {
    setLinhas((ls) => [...ls, nova]);
    if (abrir) setItem(nova.key);
  };
  return (
    <>
      <ul className="lp-lista cel-cartao fis-cel-itens" aria-label="Produtos">
        {linhas.map((x, n) => {
          const erroDoItem = e(`itens[${n}].descricao`) || e(`itens[${n}].quantidade`);
          return (
            <LinhaProduto
              key={x.key}
              data-testid="linha-produto-nota"
              foto={calc?.itens[n]?.foto_id}
              nome={x.descricao || "Item sem descrição"}
              secundaria={juntar(x.codigo && `Cód. ${x.codigo}`, `CFOP ${x.cfop || calc?.itens[n]?.cfop || "—"}`, erroDoItem && <small className="err">{erroDoItem}</small>)}
              colunas={[
                { titulo: "Quantidade", valor: comUnidade(x.quantidade || "0", x.unidade) },
                { titulo: "Preço", valor: fmt.valorUnit(decimalApi(x.valor_unit || "0")) },
                { titulo: "Total", valor: brl(subtotal(x, n)) },
              ]}
              toque={{ onClick: () => setItem(x.key), "aria-label": `Editar item ${n + 1}: ${x.descricao || "sem descrição"}` }}
            />
          );
        })}
      </ul>
      {!devolucaoVinculada && (
        <div className="fis-cel-adicionar">
          <BuscaItem tipo="produto" onPick={(s) => acrescentar(novaLinha({ item_id: s.id, descricao: s.nome, codigo: s.codigo, unidade: s.unidade_sigla || "UN", valor_unit: s.valor }), false)} />
          <Button type="button" className="cel-bt alto" onClick={() => acrescentar(novaLinha(), true)} data-testid="item-manual">
            <Plus aria-hidden="true" />
            Item sem cadastro
          </Button>
          {linhas.length > 0 && (
            <Button type="button" className="cel-bt alto" disabled={!naturezaId} onClick={() => setAjustando(true)} data-testid="ajustar-total-itens">
              <SlidersHorizontal aria-hidden="true" />
              Ajustar total
            </Button>
          )}
        </div>
      )}
      {e("itens") && <small className="err">{e("itens")}</small>}
      {t && (
        <p className="fis-cel-soma">
          <span>Total dos produtos</span>
          <b className="num">{brl(t.produtos)}</b>
        </p>
      )}
      <Folha
        aberta={!!l}
        titulo={l ? `Item ${i + 1}` : ""}
        onFechar={() => setItem(null)}
        rodape={
          <Button type="button" className="cel-bt primary alto" onClick={() => setItem(null)}>
            Concluir
          </Button>
        }
      >
        {l && (
          <div className="fis-cel-item">
            {l.item_id ? (
              <p className="fis-cel-nome">{l.descricao}</p>
            ) : (
              <Field label="Descrição" error={e(`itens[${i}].descricao`)}>
                <Input value={l.descricao} onChange={(ev) => setL(l.key, { descricao: ev.target.value })} aria-label={`Descrição do item ${i + 1}`} />
              </Field>
            )}
            <Field label="Quantidade" error={e(`itens[${i}].quantidade`)}>
              <Input className="num" inputMode="decimal" readOnly={devolucaoVinculada} value={l.quantidade} onChange={(ev) => setL(l.key, { quantidade: ev.target.value })} aria-label={`Quantidade do item ${i + 1}`} />
            </Field>
            <Field label="Preço" error={e(`itens[${i}].valor_unit`)}>
              <Input className="num" inputMode="decimal" readOnly={devolucaoVinculada} value={l.valor_unit} onChange={(ev) => setL(l.key, { valor_unit: ev.target.value })} aria-label={`Valor do item ${i + 1}`} />
            </Field>
            <p className="fis-cel-soma">
              <span>Total do item</span>
              <b className="num">{brl(subtotal(l, i))}</b>
            </p>
            {!devolucaoVinculada && (
              <>
                <Button type="button" className="cel-bt alto" aria-label={`Tributação do item ${i + 1}`} onClick={() => (setItem(null), setEditando(l.key))}>
                  <PencilSimple aria-hidden="true" />
                  Tributação do item
                </Button>
                <Button type="button" className="cel-bt alto fis-cel-perigo" aria-label={`Remover item ${i + 1}`} onClick={() => (setItem(null), setLinhas(linhas.filter((x) => x.key !== l.key)))}>
                  <Trash aria-hidden="true" />
                  Remover item
                </Button>
              </>
            )}
          </div>
        )}
      </Folha>
    </>
  );
}
