// ROB-90: o erro do armazém do aparelho (`armazem.ts`) que NÃO guardou o que lhe pediram. Arquivo sem import, para o `msgErro` (lib/erro.ts)
// reconhecer o erro sem puxar o IndexedDB e para os testes de node carregarem sem o gancho de resolução.
/** O texto de «o aparelho não guardou», num lugar só: o erro (`ArmazemIndisponivel`) e a faixa do pedido em andamento (ROB-105) o usam. */
export const textoArmazemIndisponivel = (algo = "o pedido") =>
  `Este aparelho não conseguiu salvar ${algo}. ${algo === "o pedido" ? "Envie assim que houver conexão" : "Tente novamente assim que houver conexão"} ou libere espaço no aparelho.`;

/**
 * O aparelho não guardou o dado: sem IndexedDB (janela privada antiga, bloqueio do navegador), cota cheia ou transação abortada. Quem enfileira
 * (pedido, cliente novo, visita, contagem, prospecção, entrega) não pode dizer «Na fila» nem «Gravado»: deixa o erro subir até a tela, que
 * o mostra por `msgErro` (o texto da mensagem é pronto para a pessoa).
 */
export class ArmazemIndisponivel extends Error {
  constructor(algo = "o pedido") {
    super(textoArmazemIndisponivel(algo));
    this.name = "ArmazemIndisponivel";
  }
}

/** A tela estava parada no tempo: o item que ela mostrava já saiu da fila. Estende o erro do aparelho para chegar à pessoa como ele. */
export class ItemForaDaFila extends ArmazemIndisponivel {
  constructor() {
    super();
    this.message = "Este cadastro já foi enviado ou descartado em outra aba. Nada foi alterado aqui.";
  }
}

/** Confere o booleano de uma gravação do armazém: `false` vira `ArmazemIndisponivel` (o único jeito de a escrita falhar sem lançar). */
export function exigirGravado(gravou: boolean, algo?: string): void {
  if (!gravou) throw new ArmazemIndisponivel(algo);
}
