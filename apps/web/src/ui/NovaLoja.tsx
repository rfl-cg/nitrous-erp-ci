import { ApiError } from "@nitrous/api-client";
import { Check, Trash, Warning } from "@phosphor-icons/react";
import { useEffect, useRef, useState, type ClipboardEvent } from "react";
import { cnpjCompleto, preencher, separarCNPJs } from "../lib/auto-consulta";
import { useCepAuto } from "../lib/consulta-cep";
import { msgFalhaCEP } from "../lib/consulta-cep-mapa";
import { buscarEmpresaReceita, criarLoja, useCnpjAuto, type DadosEmpresa } from "../lib/consulta-cnpj";
import { dadosDaReceita, enderecoEmLinha, mensagemErroCNPJ, normalizarReceita } from "../lib/consulta-cnpj-mapa";
import { ehSemPermissao, msgErroLocal, temErrosDeCampo } from "../lib/erro";
import { limparCNPJ, maskCEP, maskCNPJ, validarCNPJ, digits } from "../lib/format";
import { CartaoEmpresa } from "./CartaoEmpresa";
import { CnpjStatus } from "./CnpjStatus";
import { Button, Field, Input, Spinner } from "./ui";
import "./nova-loja.css";

/** O teto de uma colagem: a consulta aceita 30 por minuto. */
const MAX_COLADOS = 20;

type LojaExistente = { nome: string; cnpj?: string };
type Item = {
  cnpj: string;
  nome: string;
  situacao: "buscando" | "pronta" | "falha" | "invalida";
  dados?: Partial<DadosEmpresa>;
  aviso?: string;
  /** Quem não tem a permissão de consulta: só falta digitar o nome. */
  semConsulta?: boolean;
};

const nomeDe = (d: Partial<DadosEmpresa>) => (d.fantasia || d.razao_social || "").slice(0, 120);
const lojaDoCnpj = (lojas: LojaExistente[], cnpj: string) => lojas.find((l) => !!l.cnpj && limparCNPJ(l.cnpj) === limparCNPJ(cnpj));
const linhasDe = (d: Partial<DadosEmpresa>): [string, string][] => [["Razão social", d.razao_social ?? ""], ["Nome fantasia", d.fantasia ?? ""], ["Endereço", enderecoEmLinha(d)]];

/**
 * Loja nova pelo CNPJ (CNPJ-62), a mesma em «Configurar o Nitrous» e em Configurações → Lojas: o CNPJ é o primeiro campo, os dados aparecem
 * sozinhos e são gravados como foram mostrados. Vários CNPJs colados de uma vez viram uma lista, criada com um toque. Loja sem CNPJ próprio
 * (depósito) usa o nome e o CEP.
 */
export function NovaLoja({ lojas, rotuloNome = "Nome da loja", rotuloCnpj = "CNPJ da loja", rotuloSalvar = "Adicionar loja", aoCriar, aoCancelar, aoSujo, aoAvisar }: {
  lojas: LojaExistente[];
  rotuloNome?: string;
  rotuloCnpj?: string;
  rotuloSalvar?: string;
  /** Depois de criar uma ou mais lojas (a tela atualiza a lista e decide se fecha). */
  aoCriar: (criadas: number) => unknown;
  aoCancelar: () => void;
  aoSujo?: (sujo: boolean) => void;
  aoAvisar: (mensagem: string, tipo?: "ok" | "erro") => void;
}) {
  const [cnpj, setCnpj] = useState("");
  const [nome, setNome] = useState("");
  const [cep, setCep] = useState("");
  const [endereco, setEndereco] = useState<Partial<DadosEmpresa>>({});
  const [semCnpj, setSemCnpj] = useState(false);
  const [itens, setItens] = useState<Item[]>([]);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const anterior = useRef<Record<string, unknown>>({});
  const nomeRef = useRef(nome);
  nomeRef.current = nome;
  const campoCnpj = useRef<HTMLInputElement>(null);
  const campoNome = useRef<HTMLInputElement>(null);
  const focar = useRef<"cnpj" | "nome" | null>(null);

  const auto = useCnpjAuto({
    aoAchar: (r) => {
      const p = preencher({ nome: nomeRef.current }, { nome: nomeDe(dadosDaReceita(r)) }, anterior.current);
      anterior.current = p.anterior;
      if ("nome" in p.mudancas) setNome(p.mudancas.nome as string);
      setErros({});
    },
  });
  const estado = auto.estado(cnpj);
  const achado = estado.fase === "achou" ? dadosDaReceita(estado.dados) : undefined;
  const buscando = estado.fase === "buscando";

  const cepAtual = useRef(cep);
  cepAtual.current = cep;
  const cepAuto = useCepAuto({
    aoAchar: (r, lido) => {
      if (lido !== digits(cepAtual.current)) return;
      setEndereco({ cep: r.cep, logradouro: r.logradouro, bairro: r.bairro, cidade: r.cidade, uf: r.uf, complemento: r.complemento });
      setErros(({ cep: _cep, ...resto }) => resto);
    },
    aoFalhar: (erro) => !ehSemPermissao(erro) && setErros((e) => ({ ...e, cep: msgFalhaCEP(erro) })),
  });

  // o que a lista ainda espera consultar, em fila de três, para não estourar o limite de consultas
  const fila = useRef<string[]>([]);
  const ocupadas = useRef(0);
  const trocar = (c: string, mudar: (i: Item) => Item) => setItens((l) => l.map((i) => (i.cnpj === c ? mudar(i) : i)));
  const andar = () => {
    while (ocupadas.current < 3 && fila.current.length) {
      const c = fila.current.shift()!;
      ocupadas.current++;
      void buscarItem(c).finally(() => {
        ocupadas.current--;
        andar();
      });
    }
  };
  const buscarItem = async (c: string) => {
    trocar(c, (i) => ({ ...i, situacao: "buscando", aviso: undefined }));
    try {
      const r = await buscarEmpresaReceita(c);
      const dados = dadosDaReceita(r);
      const { alerta, situacao } = normalizarReceita(r);
      trocar(c, (i) => ({ ...i, situacao: "pronta", dados, nome: i.nome || nomeDe(dados), aviso: alerta ? `Situação ${situacao} na Receita.` : undefined }));
    } catch (e) {
      const semConsulta = ehSemPermissao(e);
      trocar(c, (i) => ({ ...i, situacao: "falha", semConsulta, aviso: semConsulta ? "Digite o nome da loja." : mensagemErroCNPJ(e) }));
    }
  };

  const colar = (e: ClipboardEvent<HTMLInputElement>) => {
    const lista = separarCNPJs(e.clipboardData.getData("text"));
    if (!lista.length) return;
    e.preventDefault();
    juntar(lista);
  };
  const juntar = (lista: string[]) => {
    const novos = lista.filter((c) => !itens.some((i) => i.cnpj === c)).slice(0, MAX_COLADOS - itens.length);
    if (lista.length > MAX_COLADOS - itens.length) aoAvisar(`Só ${MAX_COLADOS} CNPJs por vez. Cole o resto depois.`, "erro");
    setItens((l) => [...l, ...novos.map((c): Item => (cnpjCompleto(c) ? { cnpj: c, nome: "", situacao: "buscando" } : { cnpj: c, nome: "", situacao: "invalida", aviso: "CNPJ inválido. Confira os dígitos." }))]);
    fila.current.push(...novos.filter((c) => cnpjCompleto(c)));
    setCnpj("");
    andar();
  };

  const digitarCnpj = (texto: string) => {
    const valor = limparCNPJ(texto);
    setCnpj(valor);
    setErros(({ cnpj: _cnpj, ...resto }) => resto);
    // com a lista aberta, cada CNPJ completo entra nela e o campo fica livre para o próximo
    if (itens.length && cnpjCompleto(valor)) return juntar([valor]);
    auto.digitou(valor);
  };

  const sujo = !!(cnpj || nome || cep || itens.length);
  useEffect(() => {
    aoSujo?.(sujo);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- avisa só quando muda; aoSujo é recriado a cada render
  }, [sujo]);
  // eslint-disable-next-line react-hooks/exhaustive-deps -- só ao sair da tela: a loja que sai não deixa a tela suja
  useEffect(() => () => aoSujo?.(false), []);
  useEffect(() => {
    if (!focar.current) return;
    (focar.current === "cnpj" ? campoCnpj : campoNome).current?.focus();
    focar.current = null;
  });

  const limpar = () => {
    setCnpj("");
    setNome("");
    setCep("");
    setEndereco({});
    setErros({});
    anterior.current = {};
    auto.esquecer();
    cepAuto.esquecer();
    focar.current = semCnpj ? "nome" : "cnpj";
  };

  const prontos = itens.filter((i) => (i.situacao === "pronta" || (i.situacao === "falha" && i.nome.trim().length >= 2)) && !lojaDoCnpj(lojas, i.cnpj));
  const repetida = !itens.length && !semCnpj && cnpjCompleto(cnpj) ? lojaDoCnpj(lojas, cnpj) : undefined;

  const falhaDe = (e: unknown, padrao: string) => (e instanceof ApiError && temErrosDeCampo(e) ? Object.values(e.fields)[0] : msgErroLocal(e, padrao));

  const criarUma = async () => {
    const f: Record<string, string> = {};
    if (nome.trim().length < 2) f.nome = "Informe o nome da loja.";
    if (!semCnpj && cnpj && !validarCNPJ(cnpj)) f.cnpj = "CNPJ inválido. Confira os dígitos.";
    if (Object.keys(f).length) {
      setErros(f);
      if (f.cnpj) campoCnpj.current?.focus();
      else campoNome.current?.focus();
      return;
    }
    setSalvando(true);
    setErros({});
    try {
      const dados = achado ?? (endereco.cep ? endereco : undefined);
      const r = await criarLoja(nome, semCnpj ? "" : cnpj, dados);
      if (!r.completa) aoAvisar("Loja criada. Complete o endereço depois, em Configurações.", "ok");
      limpar();
      await aoCriar(1);
    } catch (e) {
      if (e instanceof ApiError && temErrosDeCampo(e)) setErros(e.fields);
      aoAvisar(falhaDe(e, "Não foi possível criar a loja."), "erro");
    } finally {
      setSalvando(false);
    }
  };

  const criarTodas = async () => {
    setSalvando(true);
    let criadas = 0;
    let incompletas = 0;
    for (const item of prontos) {
      try {
        const r = await criarLoja(item.nome.trim() || item.cnpj, item.cnpj, item.dados);
        criadas++;
        if (!r.completa) incompletas++;
        setItens((l) => l.filter((i) => i.cnpj !== item.cnpj));
      } catch (e) {
        // a que falhou fica na lista, com o motivo; as outras seguem
        trocar(item.cnpj, (i) => ({ ...i, aviso: falhaDe(e, "Não foi possível criar a loja.") }));
      }
    }
    setSalvando(false);
    if (incompletas) aoAvisar(`${incompletas === 1 ? "Uma loja ficou" : `${incompletas} lojas ficaram`} sem o endereço. Complete em Configurações.`, "ok");
    if (criadas) {
      focar.current = "cnpj";
      await aoCriar(criadas);
    }
  };

  const manual = semCnpj || estado.fase === "falha";

  return (
    <form
      className="nova-loja"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        if (salvando || buscando) return;
        void (itens.length ? criarTodas() : criarUma());
      }}
    >
      {!semCnpj && (
        <Field como="div" label={itens.length ? "Mais um CNPJ" : rotuloCnpj} error={erros.cnpj}>
          <Input
            ref={campoCnpj}
            autoFocus
            className="mono"
            aria-label={itens.length ? "Mais um CNPJ" : rotuloCnpj}
            value={maskCNPJ(cnpj)}
            inputMode="text"
            autoCapitalize="characters"
            autoComplete="off"
            enterKeyHint="go"
            placeholder="00.000.000/0000-00"
            onPaste={colar}
            onKeyDown={(e) => {
              // Enter depois de uma falha tenta a consulta de novo (e não cria a loja sem os dados)
              if (e.key !== "Enter" || estado.fase !== "falha") return;
              e.preventDefault();
              auto.consultar(cnpj);
            }}
            onChange={(e) => digitarCnpj(e.target.value)}
            data-testid="cfg-nova-cnpj"
          />
          <CnpjStatus estado={estado} comCartao={!itens.length} onBuscarDeNovo={() => auto.consultar(cnpj)} dica={itens.length ? "Cole vários de uma vez: um por linha ou separados por vírgula." : "Preenchemos o resto pelo número. Pode colar vários de uma vez."} />
        </Field>
      )}

      {itens.length > 0 ? (
        <ul className="nl-lista" data-testid="nl-lista">
          {itens.map((i) => {
            const jaEh = lojaDoCnpj(lojas, i.cnpj);
            return (
              <li key={i.cnpj} className="nl-item" data-testid="nl-item">
                <div className="nl-corpo">
                  <span className="mono nl-cnpj">{maskCNPJ(i.cnpj)}</span>
                  {i.situacao === "buscando" ? (
                    <span className="nl-estado" role="status">
                      <Spinner label="Buscando" /> Buscando na Receita…
                    </span>
                  ) : (
                    <>
                      {i.situacao !== "invalida" && <Input aria-label={`Nome da loja ${maskCNPJ(i.cnpj)}`} value={i.nome} placeholder="Nome da loja" onChange={(e) => trocar(i.cnpj, (x) => ({ ...x, nome: e.target.value }))} data-testid="nl-item-nome" />}
                      {i.dados && <small>{[i.dados.razao_social, enderecoEmLinha(i.dados)].filter(Boolean).join(" · ")}</small>}
                      {jaEh ? (
                        <span className="nl-estado alerta"><Warning weight="fill" /> Este CNPJ já é o da loja «{jaEh.nome}». Não será criada de novo.</span>
                      ) : i.aviso ? (
                        <span className="nl-estado alerta" role="status"><Warning weight="fill" /> {i.aviso}</span>
                      ) : (
                        <span className="nl-estado ok"><Check weight="bold" /> Pronta</span>
                      )}
                      {i.situacao === "falha" && !i.semConsulta && (
                        <button type="button" className="btn sm" onClick={() => void buscarItem(i.cnpj)}>Buscar de novo</button>
                      )}
                    </>
                  )}
                </div>
                <button type="button" className="icon-btn nl-tirar" aria-label={`Tirar ${maskCNPJ(i.cnpj)} da lista`} onClick={() => setItens((l) => l.filter((x) => x.cnpj !== i.cnpj))}>
                  <Trash className="ic" />
                </button>
              </li>
            );
          })}
        </ul>
      ) : (
        <>
          {!semCnpj && (buscando || achado) && (
            <CartaoEmpresa
              testid="cfg-nova-auto"
              buscando={buscando}
              linhas={linhasDe(achado ?? {})}
              cabecalho={buscando ? <><Spinner label="Buscando" /><span>Buscando na Receita…</span></> : <><span>Encontramos a empresa. Confira os dados.</span></>}
            />
          )}
          {repetida && (
            <p className="nl-estado alerta" role="status" data-testid="nl-repetida">
              <Warning weight="fill" /> Este CNPJ já é o da loja «{repetida.nome}». Confira antes de adicionar.
            </p>
          )}
          <Field label={rotuloNome} req error={erros.nome}>
            <Input ref={campoNome} autoFocus={semCnpj} value={nome} maxLength={120} onChange={(e) => (setNome(e.target.value), setErros(({ nome: _n, ...r }) => r))} data-testid="cfg-nova-nome" />
          </Field>
          {manual && (
            <Field label="CEP" error={erros.cep} hint={endereco.logradouro || endereco.cidade ? enderecoEmLinha(endereco) : "O endereço vem sozinho pelo CEP."}>
              <Input
                kind="cep"
                value={maskCEP(cep)}
                inputMode="numeric"
                onChange={(e) => {
                  setCep(e.target.value);
                  setEndereco({});
                  setErros(({ cep: _c, ...r }) => r);
                  cepAuto.digitou(e.target.value);
                }}
                data-testid="cfg-nova-cep"
              />
            </Field>
          )}
          <button
            type="button"
            className="nl-sem"
            onClick={() => {
              setSemCnpj(!semCnpj);
              setCnpj("");
              setCep("");
              setEndereco({});
              setErros({});
              auto.esquecer();
              focar.current = semCnpj ? "cnpj" : "nome";
            }}
            data-testid="nl-sem-cnpj"
          >
            {semCnpj ? "Tem CNPJ? Preencher pelo número" : "Não tem CNPJ próprio"}
          </button>
        </>
      )}

      <div className="acts">
        <button type="button" className="btn ghost" onClick={aoCancelar}>Cancelar</button>
        <Button type="submit" className="primary" carregando={salvando} disabled={itens.length ? !prontos.length : buscando} data-testid="cfg-nova-salvar">
          {itens.length > 1 && prontos.length > 1 ? `Adicionar ${prontos.length} lojas` : rotuloSalvar}
        </Button>
      </div>
    </form>
  );
}
