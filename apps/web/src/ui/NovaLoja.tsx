import { ApiError } from "@nitrous/api-client";
import { Check, Trash, Warning } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { useEffect, useRef, useState, type ClipboardEvent } from "react";
import { cnpjCompleto, separarCNPJs } from "../lib/auto-consulta";
import { useEscritor } from "../lib/useEscritor";
import { consultarCEP, useCepAuto } from "../lib/consulta-cep";
import { msgFalhaCEP } from "../lib/consulta-cep-mapa";
import { buscarEmpresaReceita, criarLoja, useCnpjAuto, type DadosEmpresa } from "../lib/consulta-cnpj";
import { dadosDaReceita, enderecoEmLinha, mensagemErroCNPJ, normalizarReceita } from "../lib/consulta-cnpj-mapa";
import { ehSemPermissao, msgErroLocal, temErrosDeCampo } from "../lib/erro";
import { limparCNPJ, maskCEP, maskCNPJ, validarCNPJ, digits } from "../lib/format";
import { sinalDeTempo, useCan, useMe } from "../lib/session";
import { CartaoEmpresa } from "./CartaoEmpresa";
import { CnpjStatus } from "./CnpjStatus";
import { Button, Field, Input, Spinner, useConfirm } from "./ui";
import "./nova-loja.css";

const enderecoDoCEP = (r: Awaited<ReturnType<typeof consultarCEP>>): Partial<DadosEmpresa> => ({ cep: r.cep, logradouro: r.logradouro, bairro: r.bairro, cidade: r.cidade, uf: r.uf, complemento: r.complemento });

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

/** Fechar a «Nova loja» com CNPJs colados que ainda não viraram loja pede confirmação. `node` é a pergunta; `aoSujo` vai no formulário. */
export function useDescarteDaLista(fechar: () => void, aoSujo?: (sujo: boolean) => void) {
  const { confirm, node } = useConfirm();
  const [n, setN] = useState(0);
  return {
    node,
    aoSujo: (sujo: boolean, naLista: number) => {
      setN(naLista);
      aoSujo?.(sujo);
    },
    fechar: async () => {
      if (n && !(await confirm("Descartar a lista?", n === 1 ? "1 CNPJ colado ainda sem loja cadastrada." : `${n} CNPJs colados ainda sem loja cadastrada.`, "Descartar", true, "Voltar à lista"))) return;
      setN(0);
      fechar();
    },
  };
}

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
  /** Depois de criar uma ou mais lojas (a tela atualiza a lista e decide se fecha). `restantes`: as que continuam na lista colada. */
  aoCriar: (criadas: number, restantes: number) => unknown;
  aoCancelar: () => void;
  /** `naLista`: quantos CNPJs colados se perderiam ao fechar. */
  aoSujo?: (sujo: boolean, naLista: number) => void;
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
  const formRef = useRef({ nome });
  formRef.current = { nome };
  // o nome que a consulta pôs: outro CNPJ (ou nenhum) tira, se ninguém mexeu
  const escritor = useEscritor<{ nome: string }>(formRef, (m) => m.nome !== undefined && setNome(m.nome));
  const campoCnpj = useRef<HTMLInputElement>(null);
  const campoNome = useRef<HTMLInputElement>(null);
  const focar = useRef<"cnpj" | "nome" | null>(null);
  const tirado = useRef<number | null>(null);
  // «Cancelar», Esc ou o X tiram o formulário da tela: o que ainda esperava o CEP não cria mais nada
  const aberto = useRef(true);
  useEffect(() => {
    aberto.current = true;
    return () => void (aberto.current = false);
  }, []);

  const auto = useCnpjAuto({
    aoAchar: (r) => {
      escritor.preencher({ nome: nomeDe(dadosDaReceita(r)) });
      setErros({});
    },
    aoSair: () => escritor.desfazer("documento"),
  });
  const estado = auto.estado(cnpj);
  const achado = estado.fase === "achou" ? dadosDaReceita(estado.dados) : undefined;
  const buscando = estado.fase === "buscando";

  const cepAtual = useRef(cep);
  cepAtual.current = cep;
  const cepAuto = useCepAuto({
    aoAchar: (r, lido) => {
      if (lido !== digits(cepAtual.current)) return;
      setEndereco(enderecoDoCEP(r));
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
    if (!salvando) juntar(lista);
  };
  const juntar = (colados: string[]) => {
    // o CNPJ inteiro que já estava no campo (com o nome dele) é a primeira linha da lista, não se perde
    const doCampo = !itens.length && !semCnpj && cnpjCompleto(cnpj) ? cnpj : "";
    const lista = doCampo ? [doCampo, ...colados.filter((c) => c !== doCampo)] : colados;
    const novos = lista.filter((c) => !itens.some((i) => i.cnpj === c)).slice(0, MAX_COLADOS - itens.length);
    if (lista.length > MAX_COLADOS - itens.length) aoAvisar(`Máximo de ${MAX_COLADOS} CNPJs por vez. Cole os demais depois.`, "erro");
    const item = (c: string): Item => {
      if (!cnpjCompleto(c)) return { cnpj: c, nome: "", situacao: "invalida", aviso: "CNPJ inválido. Confira os dígitos." };
      if (c !== doCampo) return { cnpj: c, nome: "", situacao: "buscando" };
      return { cnpj: c, nome, situacao: achado ? "pronta" : "buscando", dados: achado };
    };
    setItens((l) => [...l, ...novos.map(item)]);
    fila.current.push(...novos.filter((c) => cnpjCompleto(c) && !(c === doCampo && achado)));
    if (doCampo) esvaziar();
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
    aoSujo?.(sujo, itens.length);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- avisa só quando muda; aoSujo é recriado a cada render
  }, [sujo, itens.length]);
  // eslint-disable-next-line react-hooks/exhaustive-deps -- só ao sair da tela: a loja que sai não deixa a tela suja
  useEffect(() => () => aoSujo?.(false, 0), []);
  // a linha tirada leva o foco para a seguinte (e, sem nenhuma, volta ao campo do CNPJ)
  useEffect(() => {
    if (tirado.current === null) return;
    const botoes = campoCnpj.current?.form?.querySelectorAll<HTMLButtonElement>(".nl-tirar");
    (botoes?.[Math.min(tirado.current, botoes.length - 1)] ?? campoCnpj.current)?.focus();
    tirado.current = null;
  }, [itens.length]);
  useEffect(() => {
    if (!focar.current) return;
    (focar.current === "cnpj" ? campoCnpj : campoNome).current?.focus();
    focar.current = null;
  });

  /** Tira o que estava no formulário de uma loja só (foi criada, ou passou para a lista). */
  const esvaziar = () => {
    setNome("");
    setCep("");
    setEndereco({});
    setErros({});
    escritor.esquecer();
    auto.esquecer();
    cepAuto.esquecer();
  };
  const limpar = () => {
    setCnpj("");
    esvaziar();
    focar.current = semCnpj ? "nome" : "cnpj";
  };

  const prontos = itens.filter((i) => (i.situacao === "pronta" || i.situacao === "falha") && i.nome.trim().length >= 2 && !lojaDoCnpj(lojas, i.cnpj));
  const manual = semCnpj || estado.fase === "falha";
  const repetida = !itens.length && !semCnpj && cnpjCompleto(cnpj) ? lojaDoCnpj(lojas, cnpj) : undefined;

  const falhaDe = (e: unknown, padrao: string) => (e instanceof ApiError && temErrosDeCampo(e) ? Object.values(e.fields)[0] : msgErroLocal(e, padrao));

  const criarUma = async () => {
    const f: Record<string, string> = {};
    if (nome.trim().length < 2) f.nome = "Informe o nome da loja.";
    if (!semCnpj && cnpj && !validarCNPJ(cnpj)) f.cnpj = "CNPJ inválido. Confira os dígitos.";
    const numeros = manual ? digits(cep) : "";
    if (numeros && numeros.length !== 8) f.cep = "CEP incompleto. São 8 dígitos.";
    if (Object.keys(f).length) {
      setErros(f);
      if (f.cnpj) campoCnpj.current?.focus();
      else if (f.nome) campoNome.current?.focus();
      return;
    }
    setSalvando(true);
    setErros({});
    try {
      // salvar antes de o CEP responder não o perde: espera a consulta por até 8 s (o prazo do servidor); sem resposta, grava o que foi digitado
      let dados = achado;
      if (!dados && numeros) dados = digits(endereco.cep ?? "") === numeros ? endereco : await consultarCEP(numeros, sinalDeTempo(8_000)).then(enderecoDoCEP).catch(() => ({ cep: numeros }));
      if (!aberto.current) return aoAvisar("O cadastro foi interrompido e a loja não foi criada.", "erro");
      const r = await criarLoja(nome, semCnpj ? "" : cnpj, dados);
      if (!r.completa) aoAvisar("Loja criada. Complete o endereço depois, em Configurações.", "ok");
      limpar();
      await aoCriar(1, 0);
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
      if (!aberto.current) {
        aoAvisar("O cadastro foi interrompido. As lojas restantes da lista não foram criadas.", "erro");
        break;
      }
      try {
        const r = await criarLoja(item.nome, item.cnpj, item.dados);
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
      await aoCriar(criadas, itens.length - criadas);
    }
  };

  return (
    <form
      className="nova-loja"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        // CNPJ que já é de uma loja: só pelo botão «Adicionar mesmo assim», nunca pelo Enter
        if (salvando || buscando || repetida) return;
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
            readOnly={salvando}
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
          <CnpjStatus estado={estado} comCartao={!itens.length} onBuscarDeNovo={() => auto.consultar(cnpj)} dica={itens.length ? "Cole vários de uma vez: um por linha ou separados por vírgula." : "Os demais dados são preenchidos pelo número. É possível colar vários de uma vez."} />
        </Field>
      )}

      {itens.length > 0 ? (
        <ul className="nl-lista" data-testid="nl-lista">
          {itens.map((i, n) => {
            const jaEh = lojaDoCnpj(lojas, i.cnpj);
            return (
              <li key={i.cnpj} className="nl-item" data-testid="nl-item">
                <div className="nl-corpo" aria-live="polite">
                  <span className="mono nl-cnpj">{maskCNPJ(i.cnpj)}</span>
                  {i.situacao === "buscando" ? (
                    <span className="nl-estado">
                      <Spinner label="Buscando" /> Buscando na Receita…
                    </span>
                  ) : (
                    <>
                      {i.situacao !== "invalida" && <Input readOnly={salvando} aria-label={`Nome da loja ${maskCNPJ(i.cnpj)}`} value={i.nome} placeholder="Nome da loja" onChange={(e) => trocar(i.cnpj, (x) => ({ ...x, nome: e.target.value }))} data-testid="nl-item-nome" />}
                      {i.dados && <small>{[i.dados.razao_social, enderecoEmLinha(i.dados)].filter(Boolean).join(" · ")}</small>}
                      {jaEh ? (
                        <span className="nl-estado alerta"><Warning weight="fill" /> Este CNPJ pertence à loja «{jaEh.nome}». Não será criada novamente.</span>
                      ) : i.aviso || i.nome.trim().length < 2 ? (
                        <span className="nl-estado alerta"><Warning weight="fill" /> {i.aviso ?? "Informe o nome da loja."}</span>
                      ) : (
                        <span className="nl-estado ok"><Check weight="bold" /> Pronta</span>
                      )}
                      {i.situacao === "falha" && !i.semConsulta && (
                        <button type="button" className="btn sm" onClick={() => void buscarItem(i.cnpj)}>Buscar novamente</button>
                      )}
                    </>
                  )}
                </div>
                <button type="button" className="icon-btn nl-tirar" aria-label={`Remover ${maskCNPJ(i.cnpj)} da lista`} disabled={salvando} onClick={() => { tirado.current = n; setItens((l) => l.filter((x) => x.cnpj !== i.cnpj)); }}>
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
              cabecalho={buscando ? <><Spinner label="Buscando" /><span>Buscando na Receita…</span></> : <><span>Empresa encontrada. Confira os dados.</span></>}
            />
          )}
          {repetida && (
            <p className="nl-estado alerta" role="status" data-testid="nl-repetida">
              <Warning weight="fill" /> Este CNPJ pertence à loja «{repetida.nome}». Para criar outra com o mesmo número, toque em «Adicionar mesmo assim».
            </p>
          )}
          <Field label={rotuloNome} req error={erros.nome}>
            <Input ref={campoNome} autoFocus={semCnpj} value={nome} maxLength={120} onChange={(e) => (setNome(e.target.value), setErros(({ nome: _n, ...r }) => r))} data-testid="cfg-nova-nome" />
          </Field>
          {manual && (
            <Field label="CEP" error={erros.cep} hint={endereco.logradouro || endereco.cidade ? enderecoEmLinha(endereco) : "O endereço é preenchido automaticamente pelo CEP."}>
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
              escritor.desfazer("documento");
              auto.esquecer();
              cepAuto.esquecer();
              focar.current = semCnpj ? "cnpj" : "nome";
            }}
            data-testid="nl-sem-cnpj"
          >
            {semCnpj ? "Preencher pelo CNPJ" : "Sem CNPJ próprio"}
          </button>
        </>
      )}

      <div className="acts">
        <button type="button" className="btn ghost" onClick={aoCancelar}>Cancelar</button>
        <Button key={repetida ? "repetida" : "salvar"} type={repetida ? "button" : "submit"} onClick={repetida ? () => void criarUma() : undefined} className="primary" carregando={salvando} disabled={itens.length ? !prontos.length : buscando} data-testid="cfg-nova-salvar">
          {repetida ? "Adicionar mesmo assim" : itens.length > 1 && prontos.length > 1 ? `Adicionar ${prontos.length} lojas` : rotuloSalvar}
        </Button>
      </div>
    </form>
  );
}

/** SELETOR-63: a logomarca é o que identifica a loja no topo; o atalho, na linha da loja ativa, leva ao envio já nela. */
export function AtalhoLogomarca({ loja }: { loja: { id: string; ativo: boolean } }) {
  const can = useCan();
  const { data: me } = useMe();
  if (!loja.ativo || !can("config.empresa") || !me?.lojas.some((l) => l.id === loja.id)) return null;
  return <Link className="btn" to="/configuracoes/marca" search={{ loja: loja.id } as never}>Logomarca</Link>;
}
