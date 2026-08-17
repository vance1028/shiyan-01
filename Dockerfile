# syntax=docker/dockerfile:1

# --- build stage ---
FROM golang:1.22 AS build
ENV GOTOOLCHAIN=local \
    CGO_ENABLED=0 \
    TZ=UTC
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN go build -trimpath -ldflags="-s -w" -o /out/shiyan ./cmd/shiyan

# --- verify stage: the same checks the project runs on a workstation ---
FROM build AS verify
RUN test -z "$(gofmt -l .)"
RUN go vet ./...
RUN go test ./... -count=1

# --- runtime stage ---
FROM scratch AS runtime
COPY --from=build /out/shiyan /shiyan
ENV PORT=55317
EXPOSE 55317
USER 65532:65532
ENTRYPOINT ["/shiyan"]
