# syntax=docker/dockerfile:1
# Multi-stage build; base images pinned by digest for reproducibility.
FROM golang:1.26.3-alpine@sha256:91eda9776261207ea25fd06b5b7fed8d397dd2c0a283e77f2ab6e91bfa71079d AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/tomato ./cmd/tomato

# Distroless static image: no shell, runs as uid 65532 (nonroot).
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/tomato /tomato
COPY --from=build /src/LICENSE /licenses/LICENSE
COPY --from=build /src/THIRD_PARTY_NOTICES.md /licenses/THIRD_PARTY_NOTICES.md
COPY --from=build /src/LICENSES/third-party/ /licenses/third-party/
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/tomato"]
CMD ["api"]
