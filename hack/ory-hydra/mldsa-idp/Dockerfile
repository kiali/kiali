# Container image for the ML-DSA test OpenID provider (mldsa-idp).
# Built and deployed by ../scripts/install-mldsa-idp.sh - see that script and
# main.go for details. This is test infrastructure only; it is never published.

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /mldsa-idp .

FROM scratch
COPY --from=build /mldsa-idp /mldsa-idp
USER 1000:1000
EXPOSE 8443
ENTRYPOINT ["/mldsa-idp"]
