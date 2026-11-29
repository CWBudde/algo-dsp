#!/usr/bin/env python3
"""Generate scipy reference designs for the pass package tests.

Run from this directory:

    python3 gen_scipy_refs.py > scipy_refs.json

The Go tests never run Python; they only read the committed JSON. Every design
uses scipy's digital mode with fs given explicitly, which pre-warps the edge
frequency with tan(pi*f/fs) exactly like the Go designers. Section order and
gain distribution differ from the Go designers, so the tests compare complex
frequency responses, not coefficients.

Edge conventions (identical to the Go designers):
  cheby1: freq is the passband ripple edge, |H(freq)| = -rp dB
  cheby2: freq is the stopband edge, |H(freq)| = -rs dB
  ellip:  freq is the passband ripple edge
  bessel: norm="mag", freq is the -3.01 dB point
"""

import json
import sys

import numpy as np
import scipy
from scipy import signal

FS = 48000.0


def sos_list(sos):
    return [[float(v) for v in row] for row in sos]


def main():
    cases = []

    for btype in ("lowpass", "highpass"):
        for n in range(1, 11):
            for rp in (0.1, 0.5, 1.0, 3.0):
                for fc in (100.0, 1000.0, 10000.0):
                    sos = signal.cheby1(n, rp, fc, btype=btype, fs=FS, output="sos")
                    cases.append(dict(family="cheby1", btype=btype, order=n, fc=fc,
                                      rp=rp, rs=0.0, fs=FS, sos=sos_list(sos)))

            for rs in (20.0, 40.0, 60.0, 80.0):
                for fc in (100.0, 1000.0, 10000.0):
                    sos = signal.cheby2(n, rs, fc, btype=btype, fs=FS, output="sos")
                    cases.append(dict(family="cheby2", btype=btype, order=n, fc=fc,
                                      rp=0.0, rs=rs, fs=FS, sos=sos_list(sos)))

            for rp, rs in ((0.1, 40.0), (0.5, 60.0), (1.0, 80.0), (3.0, 40.0)):
                for fc in (100.0, 1000.0, 10000.0):
                    sos = signal.ellip(n, rp, rs, fc, btype=btype, fs=FS, output="sos")
                    cases.append(dict(family="ellip", btype=btype, order=n, fc=fc,
                                      rp=rp, rs=rs, fs=FS, sos=sos_list(sos)))

        for n in range(1, 26):
            for fc in (100.0, 1000.0, 10000.0):
                sos = signal.bessel(n, fc, btype=btype, norm="mag", fs=FS, output="sos")
                cases.append(dict(family="bessel", btype=btype, order=n, fc=fc,
                                  rp=0.0, rs=0.0, fs=FS, sos=sos_list(sos)))

    # Selective elliptic spec from the PLAN finding (K' precision).
    for btype in ("lowpass", "highpass"):
        sos = signal.ellip(6, 0.01, 150.0, 1000.0, btype=btype, fs=FS, output="sos")
        cases.append(dict(family="ellip", btype=btype, order=6, fc=1000.0,
                          rp=0.01, rs=150.0, fs=FS, sos=sos_list(sos)))

    bessel_poles = []
    for n in range(1, 26):
        _, p, _ = signal.besselap(n, norm="mag")
        bessel_poles.append(dict(order=n, re=[float(v.real) for v in p],
                                 im=[float(v.imag) for v in p]))

    json.dump(dict(generator="gen_scipy_refs.py", scipy=scipy.__version__,
                   numpy=np.__version__, cases=cases, bessel_poles=bessel_poles),
              sys.stdout, indent=None, separators=(",", ":"))
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
