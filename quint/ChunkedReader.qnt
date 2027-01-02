// The aws-chunked decoder of sigv4/chunked.go, reading a stream an attacker
// writes: any chunk sizes, any chunk with a signature that does not verify,
// the stream cut or failing anywhere, a terminal chunk or trailer that is
// wrong or missing.
//
// The phases and what moves the decoder between them are ChunkSteps,
// written out from the Go table. This module adds the lengths the decoder
// counts, which event a piece of the stream comes to (Read and nextChunk in
// chunked.go), and what the consumer was handed.
module ChunkedReaderDesign {
  import ChunkTable.* from "./ChunkTable"

  // false is the decoder. true hands out the bytes that came with a read
  // error, as it once did: checked to fail (ChunkedReaderDeliveringWithError)
  const DeliverWithError: bool

  // the signed x-amz-decoded-content-length
  pure val Declared = 4

  // "start", "data", "between", "done" or "failed"
  var phase: str
  // what the declared length still allows
  var undecoded: int
  // bytes of the current chunk not read yet
  var remaining: int
  // the current chunk's signature will verify
  var sound: bool
  // not in the code: what the consumer holds
  // bytes handed out
  var delivered: int
  // those of them in a chunk not verified (yet)
  var unverified: int
  // those of them in a chunk whose signature does not verify
  var forged: int
  // a Read failed
  var refused: bool
  // the terminal chunk and trailers the stream was accepted on: "none",
  // "authentic" or "forged"
  var ending: str

  pure val Phases = Set("start", "data", "between", "done", "failed")

  // The table the model runs on. Each mutant here is the table changed, which
  // a property must notice.
  //goint:mutant a phase has two steps for an event
  //@breaks TableIsAFunction
  //@- ChunkSteps
  //@+ ChunkSteps.union(Set({ from: "data", event: "read", to: "between" }))

  //goint:mutant a refused stream is read on
  //@breaks RefusalIsFinal
  //@- ChunkSteps
  //@+ ChunkSteps.map(t => if ((t.from, t.event) == ("data", "refused")) { ...t, to: "data" } else t)
  pure val Steps = ChunkSteps

  pure val toOf = Steps.map(t => ((t.from, t.event), t.to)).setToMap()

  // chunkedReader.advance: an event the table does not have refuses the stream.
  pure def After(p, e) = if (toOf.keys().contains((p, e))) toOf.get((p, e)) else "failed"

  action init = all {
    phase' = "start",
    undecoded' = Declared,
    remaining' = 0,
    sound' = true,
    delivered' = 0,
    unverified' = 0,
    forged' = 0,
    refused' = false,
    ending' = "none",
  }

  // A Read that fails hands out nothing.
  action Refuse = all {
    phase' = After(phase, "refused"),
    refused' = true,
    undecoded' = undecoded, remaining' = remaining, sound' = sound,
    delivered' = delivered, unverified' = unverified, forged' = forged, ending' = ending,
  }

  // nextChunk: the framing up to the next chunk's data, or to the end of the
  // stream. claimed is what the chunk header claims; verifies whether the chunk
  // is one the signature chain accepts; closes whether what follows a
  // terminal chunk (the trailers, the declared checksum) is in order.
  def NextChunk(p, claimed, verifies, closes) =

    //goint:mutant a chunk claiming more than the declared length allows is opened
    //@breaks TypeOK, Bounded
    //@- if (claimed > undecoded) "failed"
    //@- else if (claimed > 0)
    //@+ if (claimed > 0)
    if (claimed > undecoded) "failed"
    else if (claimed > 0) After(p, "opened")

    //goint:mutant a stream cut short of the declared length ends cleanly
    //@breaks DoneIsAuthentic
    //@- else if (not(verifies) or undecoded != 0 or not(closes)) "failed"
    //@+ else if (not(verifies) or not(closes)) "failed"

    //goint:mutant a terminal chunk that does not verify ends the stream
    //@breaks DoneIsAuthentic
    //@- else if (not(verifies) or undecoded != 0 or not(closes)) "failed"
    //@+ else if (undecoded != 0 or not(closes)) "failed"
    else if (not(verifies) or undecoded != 0 or not(closes)) "failed"
    else After(p, "terminated")

  // What a stream that ends in phase p was accepted on.
  def Ending(p, verifies, closes) =
    if (p != "done") ending
    else if (verifies and closes) "authentic" else "forged"

  // A Read that begins at a chunk boundary and reads the next header.
  action Header = all {
    Set("start", "between").contains(phase),
    any {
      // the CRLF or the header is malformed, or the stream ends
      Refuse,
      {
        nondet claimed = 0.to(Declared + 1).oneOf()
        nondet verifies = Set(true, false).oneOf()
        nondet closes = Set(true, false).oneOf()
        val reached = NextChunk(phase, claimed, verifies, closes)
        all {
          phase' = reached,
          refused' = (reached == "failed"),
          ending' = Ending(reached, verifies, closes),
          undecoded' = if (reached == "data") undecoded - claimed else undecoded,
          remaining' = if (reached == "data") claimed else remaining,
          sound' = if (reached == "data") verifies else sound,
          delivered' = delivered, unverified' = unverified, forged' = forged,
        }
      },
    },
  }

  // n more bytes of the current chunk are handed out.
  def Forged(n) = if (sound) forged else forged + n

  // A Read inside a chunk's data that returns n of its bytes.
  action Data = all {
    phase == "data",
    any {
      {
        nondet n = 1.to(remaining).oneOf()
        any {
          // more of the chunk to come: handed out before its signature
          all {
            n < remaining,
            phase' = After(phase, "read"),
            remaining' = remaining - n,
            delivered' = delivered + n,
            unverified' = unverified + n,
            forged' = Forged(n),
            undecoded' = undecoded, sound' = sound, refused' = refused, ending' = ending,
          },
          // the chunk's last bytes: its signature is checked first, and
          // where the declared length is used up, the terminal chunk and
          // the trailers too, all before the bytes are handed out
          {
            nondet verifies = Set(true, false).oneOf()
            nondet closes = Set(true, false).oneOf()
            nondet claimed = 0.to(1).oneOf()
            val verified = After(phase, "verified")
            val ended = if (undecoded == 0) NextChunk(verified, claimed, verifies, closes) else verified
            all {
              n == remaining,

              //goint:mutant the last bytes of a chunk are handed out without its signature
              //@breaks NothingForged
              //@- if (sound and ended != "failed") all {
              //@+ if (ended != "failed") all {
              if (sound and ended != "failed") all {
                phase' = ended,
                remaining' = 0,
                delivered' = delivered + n,

                //goint:mutant a verified chunk is still counted as unverified
                //@breaks UnverifiedIsCurrent
                //@- unverified' = 0
                //@+ unverified' = unverified
                unverified' = 0,
                forged' = Forged(n),

                //goint:mutant the end of the stream is not recorded
                //@breaks DoneIsComplete
                //@- ending' = Ending(ended, verifies, closes)
                //@+ ending' = ending
                ending' = Ending(ended, verifies, closes),
                undecoded' = undecoded, sound' = sound, refused' = refused,
              } else Refuse,
            }
          },
          // the read fails or the stream ends, n bytes having come with it
          all {
            phase' = After(phase, "refused"),
            refused' = true,
            delivered' = if (DeliverWithError) delivered + n else delivered,
            unverified' = if (DeliverWithError) unverified + n else unverified,
            forged' = if (DeliverWithError) Forged(n) else forged,
            undecoded' = undecoded, remaining' = remaining, sound' = sound, ending' = ending,
          },
        }
      },
      // the read fails with no bytes
      Refuse,
    },
  }

  action step = any { Header, Data }

  // No two steps of the table are of one phase and event.
  invariant TableIsAFunction = Steps.forall(t => Steps.forall(u =>
    (t.from == u.from and t.event == u.event) implies t == u))

  invariant TypeOK = and {
    Phases.contains(phase),
    0.to(Declared).contains(undecoded),
    0.to(Declared).contains(remaining),
    0.to(Declared).contains(delivered),
    0.to(Declared).contains(unverified),
    0.to(Declared).contains(forged),
  }

  // A stream that was refused stays refused: no later Read resumes it.
  invariant RefusalIsFinal = refused iff phase == "failed"

  // Bytes of a chunk whose signature does not verify are handed out only
  // ahead of that signature, in a stream that is then refused: an accepted
  // stream holds none, nor does a consumer that holds the declared length.
  invariant NothingForged = and {
    forged > 0 implies Set("data", "failed").contains(phase),
    (phase == "data" and sound) implies forged == 0,
  }

  // The decoded stream never exceeds the declared length.
  invariant Bounded = delivered <= Declared

  // A consumer that holds the declared length — where every SDK stops
  // reading — holds verified chunks only, and the stream was verified to its
  // end: nothing it holds waits for a signature it will never read up to.
  invariant FullIsVerified =
    (Declared > 0 and delivered == Declared) implies (phase == "done" and unverified == 0)

  // An accepted stream delivered exactly the declared length, all verified,
  // and ended in a terminal chunk the signature chain accepts with its
  // trailers in order: a truncated stream does not read as a complete
  // shorter one.
  invariant DoneIsComplete = phase == "done" iff ending != "none"
  invariant DoneIsAuthentic =
    phase == "done" implies (delivered == Declared and unverified == 0 and ending == "authentic")

  // Bytes are handed out unverified only from the chunk being read, and that
  // chunk still fits in the declared length — so a consumer reading to it
  // reaches the chunk's signature.
  invariant UnverifiedIsCurrent = and {
    Set("start", "between", "done").contains(phase) implies unverified == 0,
    phase == "data" implies (remaining > 0 and delivered + remaining + undecoded == Declared),
  }
}

// The decoder as it is.
module ChunkedReader {
  import ChunkedReaderDesign(DeliverWithError = false).*
}

// The decoder as it was before a failed Read stopped handing out the bytes
// that came with the error.
module ChunkedReaderDeliveringWithError {
  import ChunkedReaderDesign(DeliverWithError = true).*
}
