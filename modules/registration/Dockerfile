# Build locally first: mise run //modules/registration:build
FROM gcr.io/distroless/base-debian12:nonroot
COPY dist/registration /registration
EXPOSE 8082
ENTRYPOINT ["/registration"]
CMD ["service"]
