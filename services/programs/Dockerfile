# The closed place the programs Lili writes are tried in (internal/codebox): Python with tkinter, and a screen
# that nobody sees for the programs with a window. Nothing of this computer is in it.
#
#   docker build -t lili-programs:1 services/programs
#
# The name is codebox.Image. A run never downloads or builds it, so after a change here give it a new number.
FROM python:3.15-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends libtk8.6 xvfb fonts-dejavu-core \
 && rm -rf /var/lib/apt/lists/*
