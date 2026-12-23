# syntax=docker/dockerfile:1
FROM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS build
WORKDIR /src
COPY . .
# nodynamic: libwebp through wasm2go instead of dlopen, so the binary stays static.
RUN CGO_ENABLED=0 go build -tags nodynamic -trimpath -ldflags="-s -w" -o /out/hyperhack .

FROM gcr.io/distroless/static-debian13:nonroot@sha256:aafe993665bf6200db38a02c11a9351e782a84b6a45e7f33b6695638c88e3931
COPY --from=build /out/hyperhack /hyperhack
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/hyperhack"]
