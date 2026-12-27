#!/bin/sh
# Builds Kojelauta.dll for .NET 3.5, which both games use.
# Needs: mono-mcs, and https://github.com/mono/reference-assemblies in $REFS
set -e
cd "$(dirname "$0")"; : "${REFS:?set REFS to the reference-assemblies folder}"
O=$(mktemp -d); trap 'rm -rf "$O"' EXIT
C="mcs -nostdlib -noconfig -target:library -r:$REFS/v2.0/mscorlib.dll -r:$REFS/v2.0/System.dll -r:$REFS/v2.0/System.Core.dll"
$C -out:$O/UnityEngine.dll stubs/UnityEngine.cs
$C -out:$O/PlayMaker.dll -r:$O/UnityEngine.dll stubs/PlayMaker.cs
$C -out:$O/MSCLoader.dll stubs/MSCLoader.cs
$C -optimize -out:../app/mod/Kojelauta.dll -r:$O/UnityEngine.dll -r:$O/PlayMaker.dll -r:$O/MSCLoader.dll Kojelauta.cs
