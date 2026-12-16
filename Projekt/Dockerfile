# One image definition for every service; pick it with --build-arg SERVICE=<name>.
# Official images come from the AWS ECR Public mirror of Docker Hub: no Docker Hub rate limits in CI.
FROM public.ecr.aws/docker/library/golang:1.27-alpine AS build
ARG SERVICE
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/service ./cmd/${SERVICE}

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/service /service
ENTRYPOINT ["/service"]
