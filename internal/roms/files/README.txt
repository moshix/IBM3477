The build script (build.bash) copies the verified terminal
ROM images into this directory so they are embedded in the binaries:

  ibm3477_part1.bin  ibm3477_part2.bin   IBM 3477 (E0000 / C0000)
  IBM3486.bin                            IBM 3486 (80000-FFFFF)

Each model is found on its own (board.ROMSource): a binary built
without one model's ROMs still runs the other and the page does not
offer the missing model.

The *.bin files are IBM firmware and are not committed (see .gitignore).
